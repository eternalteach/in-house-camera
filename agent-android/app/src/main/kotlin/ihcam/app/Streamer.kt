package ihcam.app

import android.util.Log
import ihcam.core.Backoff
import org.json.JSONException
import org.webrtc.CandidatePairChangeEvent
import org.webrtc.DataChannel
import org.webrtc.IceCandidate
import org.webrtc.MediaConstraints
import org.webrtc.MediaStream
import org.webrtc.MediaStreamTrack
import org.webrtc.PeerConnection
import org.webrtc.RtpTransceiver
import org.webrtc.SdpObserver
import org.webrtc.SessionDescription
import java.io.IOException
import java.security.GeneralSecurityException
import java.util.concurrent.CompletableFuture
import java.util.concurrent.ExecutionException
import java.util.concurrent.ScheduledExecutorService
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit
import java.util.concurrent.TimeoutException

enum class State { SCANNING, CONNECTING, LIVE, WAITING, OFF, REMOVED, WRONG_SERVER, CAMERA_ERROR }

/**
 * Keeps the video going to the server and does what the server says. All of it
 * runs on [worker], one step after the other.
 */
class Streamer(
    private val camera: CameraSource,
    private val pairing: Pairing,
    private val worker: ScheduledExecutorService,
    private val health: () -> Health,
    private val onState: (State) -> Unit,
    private val onPreviewSeconds: (Int) -> Unit,
) {
    private val server = ServerClient(pairing.host, pairing.pin)
    private val backoff = Backoff()
    private var connection: PeerConnection? = null
    private var retry: ScheduledFuture<*>? = null
    private var beat: ScheduledFuture<*>? = null
    private var enabled = true
    private var refusals = 0
    private var stopped = false

    fun start() {
        beat = worker.scheduleWithFixedDelay({ step(::heartbeat) }, HEARTBEAT_SECONDS, HEARTBEAT_SECONDS, TimeUnit.SECONDS)
        worker.execute { step(::connect) }
    }

    /** Must run on the worker. */
    fun stop() {
        stopped = true
        beat?.cancel(false)
        disconnect()
    }

    /** The camera failed: try to open it again after a pause. */
    fun cameraFailed() = worker.execute {
        if (stopped || !enabled) return@execute
        camera.stop()
        disconnect()
        onState(State.CAMERA_ERROR)
        tryLater()
    }

    // An exception that leaves a task of the worker would end the heartbeat
    // without a trace, so every step ends here.
    private fun step(work: () -> Unit) {
        if (stopped) return
        try {
            work()
        } catch (e: KeyGone) {
            removed(e)
        } catch (e: WrongServer) {
            fail(State.WRONG_SERVER, e)
        } catch (e: Refused) {
            // A single 401 can be a late answer. Several mean that this phone
            // was deleted on the server.
            refusals = if (e.status == 401) refusals + 1 else 0
            if (refusals >= 3) removed(e) else fail(State.WAITING, e)
        } catch (e: IOException) {
            fail(State.WAITING, e)
        } catch (e: JSONException) {
            fail(State.WAITING, e)
        } catch (e: GeneralSecurityException) {
            fail(State.WAITING, e)
        }
    }

    private fun fail(state: State, reason: Exception) {
        Log.w(TAG, "not connected", reason)
        if (connection?.connectionState() == PeerConnection.PeerConnectionState.CONNECTED) return // the video goes on
        if (retry?.isDone == false) return // the next try is already set
        disconnect()
        if (enabled) onState(state)
        tryLater()
    }

    private fun removed(reason: Exception) {
        Log.w(TAG, "this phone is no longer known", reason)
        stop()
        camera.stop()
        onState(State.REMOVED)
    }

    private fun tryLater() {
        if (stopped || !enabled || retry?.isDone == false) return
        retry = worker.schedule({ step(::connect) }, backoff.next().toLong(), TimeUnit.SECONDS)
    }

    private fun connect() {
        if (!enabled) return
        disconnect()
        onState(State.CONNECTING)
        camera.start()
        val config = PeerConnection.RTCConfiguration(emptyList()).apply {
            tcpCandidatePolicy = PeerConnection.TcpCandidatePolicy.DISABLED
            bundlePolicy = PeerConnection.BundlePolicy.MAXBUNDLE
        }
        val pc = camera.factory.createPeerConnection(config, Events()) ?: throw IOException("no connection object")
        connection = pc
        val sendOnly = RtpTransceiver.RtpTransceiverInit(RtpTransceiver.RtpTransceiverDirection.SEND_ONLY)
        val video = pc.addTransceiver(camera.video, sendOnly)
        val h264 = camera.factory.getRtpSenderCapabilities(MediaStreamTrack.MediaType.MEDIA_TYPE_VIDEO).codecs.filter { it.name.equals("H264", ignoreCase = true) }
        if (h264.isEmpty()) throw IOException("this phone has no H.264 encoder")
        video.setCodecPreferences(h264)
        video.sender.parameters = video.sender.parameters.apply { encodings.forEach { it.maxBitrateBps = MAX_BITS_PER_SECOND } }
        camera.audio?.let { pc.addTransceiver(it, sendOnly) }

        val offer = pc.finish { createOffer(it, MediaConstraints()) }
        pc.finish { setLocalDescription(it, offer) }
        val answer = server.publish(pairing.device, offer!!.description)
        pc.finish { setRemoteDescription(it, SessionDescription(SessionDescription.Type.ANSWER, answer)) }
        refusals = 0
    }

    private fun disconnect() {
        retry?.cancel(false)
        retry = null
        connection?.dispose()
        connection = null
    }

    private fun heartbeat() {
        val orders = server.heartbeat(pairing.device, health())
        refusals = 0
        onPreviewSeconds(orders.previewSeconds)
        if (orders.enabled == enabled) return
        enabled = orders.enabled
        if (enabled) {
            backoff.reset()
            connect()
        } else {
            disconnect()
            camera.stop()
            onState(State.OFF)
        }
    }

    private fun changed(from: PeerConnection.PeerConnectionState) = worker.execute {
        val now = connection?.connectionState() ?: return@execute
        if (stopped || now != from) return@execute // about an earlier connection
        when (now) {
            PeerConnection.PeerConnectionState.CONNECTED -> {
                backoff.reset()
                onState(State.LIVE)
            }
            PeerConnection.PeerConnectionState.FAILED, PeerConnection.PeerConnectionState.DISCONNECTED -> {
                disconnect()
                onState(State.WAITING)
                tryLater()
            }
            else -> Unit
        }
    }

    /** Runs one WebRTC step and waits for its result. */
    private fun PeerConnection.finish(step: PeerConnection.(SdpObserver) -> Unit): SessionDescription? {
        val result = CompletableFuture<SessionDescription?>()
        step(object : SdpObserver {
            override fun onCreateSuccess(description: SessionDescription) = Unit.also { result.complete(description) }
            override fun onSetSuccess() = Unit.also { result.complete(null) }
            override fun onCreateFailure(reason: String?) = Unit.also { result.completeExceptionally(IOException(reason)) }
            override fun onSetFailure(reason: String?) = Unit.also { result.completeExceptionally(IOException(reason)) }
        })
        return try {
            result.get(10, TimeUnit.SECONDS)
        } catch (e: ExecutionException) {
            throw IOException("WebRTC refused a step", e.cause)
        } catch (e: TimeoutException) {
            throw IOException("WebRTC gave no answer", e)
        }
    }

    private inner class Events : PeerConnection.Observer {
        override fun onConnectionChange(state: PeerConnection.PeerConnectionState) = changed(state)
        override fun onSignalingChange(state: PeerConnection.SignalingState) = Unit
        override fun onIceConnectionChange(state: PeerConnection.IceConnectionState) = Unit
        override fun onIceConnectionReceivingChange(receiving: Boolean) = Unit
        override fun onIceGatheringChange(state: PeerConnection.IceGatheringState) = Unit
        override fun onIceCandidate(candidate: IceCandidate) = Unit // the server finds this phone by its packets
        override fun onIceCandidatesRemoved(candidates: Array<IceCandidate>) = Unit
        override fun onSelectedCandidatePairChanged(event: CandidatePairChangeEvent) = Unit
        override fun onAddStream(stream: MediaStream) = Unit
        override fun onRemoveStream(stream: MediaStream) = Unit
        override fun onDataChannel(channel: DataChannel) = Unit
        override fun onRenegotiationNeeded() = Unit
    }

    private companion object {
        const val TAG = "ihcam"
        const val HEARTBEAT_SECONDS = 10L
        const val MAX_BITS_PER_SECOND = 4_000_000
    }
}
