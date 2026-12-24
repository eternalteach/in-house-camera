package ihcam.app

import android.Manifest
import android.annotation.SuppressLint
import android.app.Activity
import android.app.AlertDialog
import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.Intent
import android.content.ServiceConnection
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager
import android.os.SystemClock
import android.provider.Settings
import android.view.MotionEvent
import android.view.View
import android.view.WindowManager
import android.widget.Button
import android.widget.FrameLayout
import android.widget.TextView
import ihcam.core.PairingLink
import ihcam.core.PreviewTimer
import org.webrtc.RendererCommon
import org.webrtc.SurfaceViewRenderer
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors

/** Shows what the camera sees for 15 seconds and then switches the screen off. */
class MainActivity : Activity() {
    private val main = Handler(Looper.getMainLooper())
    private val timer = PreviewTimer(SystemClock::elapsedRealtime)
    private val admin by lazy { ComponentName(this, ScreenOffAdmin::class.java) }
    private val policy by lazy { getSystemService(DevicePolicyManager::class.java) }
    private val status by lazy { findViewById<TextView>(R.id.status) }
    private val hint by lazy { findViewById<TextView>(R.id.hint) }

    private var service: CameraService? = null
    private var bound = false
    private var preview: SurfaceViewRenderer? = null
    private var scanner: QrScanner? = null
    private var scanWorker: ExecutorService? = null
    private var pairing = false
    private var asked = false
    private var settingsIfRefused = false
    private var scanMessage = R.string.scan_hint

    private val connection = object : ServiceConnection {
        override fun onServiceConnected(name: ComponentName, binder: IBinder) {
            service = (binder as CameraService.Local).service.also { it.onChange = ::refresh }
            attachPreview()
            refresh()
        }

        override fun onServiceDisconnected(name: ComponentName) {
            service = null
        }
    }

    override fun onCreate(saved: Bundle?) {
        super.onCreate(saved)
        setContentView(R.layout.main)
        findViewById<Button>(R.id.allow).setOnClickListener {
            settingsIfRefused = true
            askPermissions()
        }
        findViewById<Button>(R.id.screen_off).setOnClickListener {
            startActivity(
                Intent(DevicePolicyManager.ACTION_ADD_DEVICE_ADMIN)
                    .putExtra(DevicePolicyManager.EXTRA_DEVICE_ADMIN, admin)
                    .putExtra(DevicePolicyManager.EXTRA_ADD_EXPLANATION, getString(R.string.admin_explanation)),
            )
        }
        findViewById<Button>(R.id.battery).setOnClickListener { askBattery() }
        findViewById<Button>(R.id.unpair).setOnClickListener { askUnpair() }
        prepareHold()
    }

    override fun onStart() {
        super.onStart()
        if (granted(Manifest.permission.CAMERA)) {
            startCamera()
        } else if (!asked) {
            asked = true // later only the button asks, or a refusal would never end
            askPermissions()
        }
    }

    // Runs when the app opens, and each time somebody switches the screen on.
    override fun onResume() {
        super.onResume()
        showAgain()
        tick.run()
        refresh()
    }

    override fun onPause() {
        main.removeCallbacks(tick)
        super.onPause()
    }

    // The screen goes off or another app comes up: filming goes on in the service.
    override fun onStop() {
        detachPreview()
        service?.onChange = {}
        service = null
        if (bound) unbindService(connection)
        bound = false
        super.onStop()
    }

    override fun dispatchTouchEvent(event: MotionEvent): Boolean {
        if (event.actionMasked == MotionEvent.ACTION_DOWN) showAgain()
        return super.dispatchTouchEvent(event)
    }

    // The 15 seconds

    private val tick = object : Runnable {
        override fun run() {
            val filming = service != null && service?.state != State.SCANNING
            if (!filming) timer.show() // nobody can scan a code with the screen off
            if (timer.shouldTurnOff()) {
                screenOff()
            } else {
                main.postDelayed(this, 500)
            }
            showCountdown(filming)
        }
    }

    private fun showAgain() {
        service?.let { timer.seconds = it.previewSeconds }
        timer.show()
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        main.removeCallbacks(tick)
        main.postDelayed(tick, 500)
    }

    private fun screenOff() {
        window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        if (policy.isAdminActive(admin)) policy.lockNow() // otherwise the system does it after its own time
    }

    private fun showCountdown(filming: Boolean) {
        if (!filming) return
        hint.text = if (policy.isAdminActive(admin)) {
            getString(R.string.screen_off_in, (timer.millisLeft() + 999) / 1000)
        } else {
            getString(R.string.screen_off_by_system)
        }
    }

    @SuppressLint("ClickableViewAccessibility") // holding is the function of this button
    private fun prepareHold() {
        findViewById<Button>(R.id.hold).setOnTouchListener { view, event ->
            when (event.actionMasked) {
                MotionEvent.ACTION_DOWN -> timer.hold(true)
                MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> timer.hold(false)
            }
            view.onTouchEvent(event)
        }
    }

    // The camera

    private fun startCamera() {
        val intent = Intent(this, CameraService::class.java)
        startForegroundService(intent)
        bound = bindService(intent, connection, BIND_AUTO_CREATE)
    }

    private fun attachPreview() {
        val camera = service?.camera ?: return
        preview = SurfaceViewRenderer(this).also {
            it.init(camera.egl.eglBaseContext, null)
            it.setScalingType(RendererCommon.ScalingType.SCALE_ASPECT_FIT)
            findViewById<FrameLayout>(R.id.preview).addView(it)
            camera.show(it)
        }
    }

    private fun detachPreview() {
        val camera = service?.camera
        scanner?.let { camera?.hide(it) }
        scanner = null
        scanWorker?.shutdown()
        scanWorker = null
        preview?.let {
            camera?.hide(it)
            findViewById<FrameLayout>(R.id.preview).removeView(it)
            it.release()
        }
        preview = null
    }

    private fun refresh() {
        val state = service?.state
        val mayFilm = granted(Manifest.permission.CAMERA)
        findViewById<View>(R.id.allow).visibility = if (mayFilm) View.GONE else View.VISIBLE
        findViewById<View>(R.id.controls).visibility = if (state != null && state != State.SCANNING) View.VISIBLE else View.GONE
        findViewById<View>(R.id.screen_off).visibility = if (policy.isAdminActive(admin)) View.GONE else View.VISIBLE
        findViewById<View>(R.id.battery).visibility = if (ignoresBattery()) View.GONE else View.VISIBLE
        when {
            !mayFilm -> say(R.string.permissions_needed)
            state == null -> Unit
            state == State.SCANNING -> {
                scan()
                say(if (pairing) R.string.pairing else scanMessage)
            }
            else -> status.setText(state.text)
        }
    }

    private fun say(text: Int) {
        status.text = getText(text)
        hint.text = ""
    }

    // Pairing

    private fun scan() {
        val camera = service?.camera ?: return
        if (scanner != null) return
        val worker = Executors.newSingleThreadExecutor()
        scanWorker = worker
        scanner = QrScanner(worker) { text -> main.post { found(text) } }.also(camera::show)
    }

    private fun found(text: String) {
        val service = service ?: return
        if (pairing || service.state != State.SCANNING) return
        val link = PairingLink.parse(text)
        if (link == null) {
            scanMessage = R.string.scan_other
            refresh()
            return
        }
        pairing = true
        refresh()
        service.pair(link) { problem ->
            pairing = false
            scanMessage = when (problem) {
                null -> R.string.scan_hint
                is WrongServer -> R.string.pairing_wrong_server
                is Refused -> R.string.pairing_refused
                else -> R.string.pairing_failed
            }
            if (problem == null) {
                scanner?.let { service.camera.hide(it) }
                scanner = null
                showAgain()
            }
            refresh()
        }
    }

    private fun askUnpair() {
        AlertDialog.Builder(this)
            .setMessage(R.string.unpair_question)
            .setPositiveButton(R.string.yes) { _, _ -> service?.unpair() }
            .setNegativeButton(R.string.no, null)
            .show()
    }

    // Permissions

    private fun granted(permission: String) = checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED

    private fun askPermissions() {
        val wanted = mutableListOf(Manifest.permission.CAMERA, Manifest.permission.RECORD_AUDIO)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) wanted += Manifest.permission.POST_NOTIFICATIONS
        requestPermissions(wanted.toTypedArray(), 1)
    }

    override fun onRequestPermissionsResult(code: Int, permissions: Array<String>, results: IntArray) {
        super.onRequestPermissionsResult(code, permissions, results)
        if (granted(Manifest.permission.CAMERA)) {
            if (!bound) startCamera()
        } else if (settingsIfRefused && !shouldShowRequestPermissionRationale(Manifest.permission.CAMERA)) {
            // Android no longer asks after two refusals, so only its settings help.
            startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:$packageName")))
        }
        settingsIfRefused = false
        refresh()
    }

    private fun ignoresBattery() = getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(packageName)

    @SuppressLint("BatteryLife") // a camera that sleeps is no camera
    private fun askBattery() = startActivity(Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:$packageName")))
}
