package ihcam.app

import android.Manifest
import android.annotation.SuppressLint
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.net.wifi.WifiManager
import android.os.BatteryManager
import android.os.Binder
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager
import android.util.Log
import ihcam.core.PairingLink
import java.io.IOException
import java.security.GeneralSecurityException
import java.util.concurrent.ScheduledThreadPoolExecutor
import java.util.concurrent.ThreadPoolExecutor
import java.util.concurrent.TimeUnit

/**
 * Films and sends while the screen is off. Android allows starting it only
 * while the app is visible, so [MainActivity] starts it (design 5.3).
 */
class CameraService : Service() {
    inner class Local : Binder() {
        val service get() = this@CameraService
    }

    lateinit var camera: CameraSource
        private set
    var state = State.SCANNING
        private set
    var previewSeconds = 15
        private set

    /** Called on the main thread after each change. */
    var onChange: () -> Unit = {}

    private val main = Handler(Looper.getMainLooper())
    private lateinit var worker: ScheduledThreadPoolExecutor
    private lateinit var awake: PowerManager.WakeLock
    private lateinit var wifi: WifiManager.WifiLock
    @Volatile private var streamer: Streamer? = null

    override fun onBind(intent: Intent?): IBinder = Local()

    override fun onCreate() {
        super.onCreate()
        val sound = checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
        goForeground(sound)
        // WebRTC can still report something while the service ends. That is dropped.
        worker = ScheduledThreadPoolExecutor(1, ThreadPoolExecutor.DiscardPolicy())
        camera = CameraSource(this, sound) { reason ->
            Log.w(TAG, "camera: $reason")
            main.post {
                val s = streamer
                if (s != null) s.cameraFailed() else openAgainForScanning()
            }
        }
        stayAwake()
        val pairing = Pairing.load(this)
        if (pairing != null) stream(pairing) else worker.execute { camera.start() }
    }

    // Android would start the service again in the background, where it may not
    // open the camera. Opening the app starts it.
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int = START_NOT_STICKY

    override fun onDestroy() {
        onChange = {}
        worker.execute {
            streamer?.stop()
            camera.release()
        }
        worker.shutdown()
        if (awake.isHeld) awake.release()
        if (wifi.isHeld) wifi.release()
        super.onDestroy()
    }

    private fun openAgainForScanning() {
        worker.schedule({
            if (streamer == null) {
                camera.stop()
                camera.start()
            }
        }, 3, TimeUnit.SECONDS)
    }

    /** Uses a QR code. The result comes on the main thread: null is success. */
    fun pair(link: PairingLink, done: (Exception?) -> Unit) = worker.execute {
        val result: Exception? = try {
            val device = ServerClient(link.host, link.pin).pair(link.code, Build.MODEL.take(40), DeviceKey.create())
            Pairing.save(this, link.host, link.pin, device)
            null
        } catch (e: IOException) {
            Log.w(TAG, "pairing failed", e)
            e
        } catch (e: GeneralSecurityException) {
            Log.w(TAG, "no key for pairing", e)
            e
        }
        main.post {
            if (result == null) Pairing.load(this)?.let(::stream)
            done(result)
        }
    }

    fun unpair() {
        val old = streamer
        streamer = null
        Pairing.clear(this)
        worker.execute {
            old?.stop()
            DeviceKey.delete()
            camera.start()
        }
        set(State.SCANNING)
    }

    private fun stream(pairing: Pairing) {
        set(State.CONNECTING)
        streamer = Streamer(
            camera, pairing, worker, ::health,
            onState = { main.post { if (streamer != null) set(it) } },
            onPreviewSeconds = { main.post { previewSeconds = it } },
        ).also { it.start() }
    }

    private fun set(next: State) {
        state = next
        getSystemService(NotificationManager::class.java).notify(NOTIFICATION, notification())
        onChange()
    }

    private fun health(): Health {
        val battery = registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED))
        val level = battery?.getIntExtra(BatteryManager.EXTRA_LEVEL, 0) ?: 0
        val scale = battery?.getIntExtra(BatteryManager.EXTRA_SCALE, 100) ?: 100
        return Health(
            battery = level * 100 / scale,
            charging = (battery?.getIntExtra(BatteryManager.EXTRA_PLUGGED, 0) ?: 0) != 0,
            temperature = (battery?.getIntExtra(BatteryManager.EXTRA_TEMPERATURE, 0) ?: 0) / 10.0,
        )
    }

    private fun goForeground(sound: Boolean) {
        val channel = NotificationChannel(CHANNEL, getString(R.string.channel_name), NotificationManager.IMPORTANCE_LOW)
        getSystemService(NotificationManager::class.java).createNotificationChannel(channel)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            val microphone = if (sound) ServiceInfo.FOREGROUND_SERVICE_TYPE_MICROPHONE else 0
            startForeground(NOTIFICATION, notification(), ServiceInfo.FOREGROUND_SERVICE_TYPE_CAMERA or microphone)
        } else {
            startForeground(NOTIFICATION, notification()) // Android 10 has no camera type yet
        }
    }

    private fun notification(): Notification {
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        return Notification.Builder(this, CHANNEL)
            .setSmallIcon(R.drawable.notification)
            .setContentTitle(getString(state.text))
            .setContentIntent(open)
            .setOngoing(true)
            .build()
    }

    @SuppressLint("WakelockTimeout") // filming has no planned end
    private fun stayAwake() {
        awake = getSystemService(PowerManager::class.java).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "ihcam:filming").apply { acquire() }
        @Suppress("DEPRECATION") // its successor works only while the screen is on
        wifi = (applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager)
            .createWifiLock(WifiManager.WIFI_MODE_FULL_HIGH_PERF, "ihcam:filming").apply { acquire() }
    }

    private companion object {
        const val TAG = "ihcam"
        const val CHANNEL = "filming"
        const val NOTIFICATION = 1
    }
}

val State.text: Int
    get() = when (this) {
        State.SCANNING -> R.string.app_name
        State.CONNECTING -> R.string.state_connecting
        State.LIVE -> R.string.state_live
        State.WAITING -> R.string.state_waiting
        State.OFF -> R.string.state_off
        State.REMOVED -> R.string.state_removed
        State.WRONG_SERVER -> R.string.state_wrong_server
        State.CAMERA_ERROR -> R.string.state_camera_error
    }
