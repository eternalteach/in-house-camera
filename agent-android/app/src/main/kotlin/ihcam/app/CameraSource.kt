package ihcam.app

import android.content.Context
import org.webrtc.Camera2Enumerator
import org.webrtc.CameraVideoCapturer
import org.webrtc.DefaultVideoEncoderFactory
import org.webrtc.EglBase
import org.webrtc.MediaConstraints
import org.webrtc.PeerConnectionFactory
import org.webrtc.SurfaceTextureHelper
import org.webrtc.VideoSink
import org.webrtc.VideoTrack
import org.webrtc.AudioTrack
import org.webrtc.audio.JavaAudioDeviceModule

/** The camera and the microphone. One picture feeds the screen and the server. */
class CameraSource(private val context: Context, withSound: Boolean, private val onError: (String) -> Unit) {
    val egl: EglBase = EglBase.create()
    val factory: PeerConnectionFactory
    val video: VideoTrack
    val audio: AudioTrack?

    private val sound = JavaAudioDeviceModule.builder(context).createAudioDeviceModule()
    private val source: org.webrtc.VideoSource
    private val textures = SurfaceTextureHelper.create("camera", egl.eglBaseContext)
    private var capturer: CameraVideoCapturer? = null

    init {
        PeerConnectionFactory.initialize(PeerConnectionFactory.InitializationOptions.builder(context).createInitializationOptions())
        factory = PeerConnectionFactory.builder()
            .setAudioDeviceModule(sound)
            .setVideoEncoderFactory(DefaultVideoEncoderFactory(egl.eglBaseContext, false, false))
            .createPeerConnectionFactory()
        source = factory.createVideoSource(false)
        video = factory.createVideoTrack("video", source)
        audio = if (withSound) factory.createAudioTrack("audio", factory.createAudioSource(MediaConstraints())) else null
    }

    val filming get() = capturer != null

    fun start() {
        if (capturer != null) return
        val cameras = Camera2Enumerator(context)
        val name = cameras.deviceNames.firstOrNull(cameras::isBackFacing) ?: cameras.deviceNames.firstOrNull()
        if (name == null) {
            onError("no camera")
            return
        }
        capturer = cameras.createCapturer(name, Events()).also {
            it.initialize(textures, context, source.capturerObserver)
            it.startCapture(WIDTH, HEIGHT, FRAMES)
        }
    }

    /** Lets go of the camera, so the phone shows that it is not in use. */
    fun stop() {
        capturer?.run {
            stopCapture()
            dispose()
        }
        capturer = null
    }

    fun show(sink: VideoSink) = video.addSink(sink)

    fun hide(sink: VideoSink) = video.removeSink(sink)

    fun release() {
        stop()
        video.dispose()
        audio?.dispose()
        source.dispose()
        textures.dispose()
        factory.dispose()
        sound.release()
        egl.release()
    }

    private inner class Events : CameraVideoCapturer.CameraEventsHandler {
        override fun onCameraError(reason: String) = onError(reason)
        override fun onCameraDisconnected() = onError("another app took the camera")
        override fun onCameraFreezed(reason: String) = onError(reason)
        override fun onCameraOpening(name: String) = Unit
        override fun onFirstFrameAvailable() = Unit
        override fun onCameraClosed() = Unit
    }

    private companion object {
        const val WIDTH = 1920
        const val HEIGHT = 1080
        const val FRAMES = 15
    }
}
