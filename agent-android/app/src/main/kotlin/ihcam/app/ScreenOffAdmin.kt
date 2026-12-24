package ihcam.app

import android.app.admin.DeviceAdminReceiver

/** Exists so that the app may switch the screen off. It can do nothing else. */
class ScreenOffAdmin : DeviceAdminReceiver()
