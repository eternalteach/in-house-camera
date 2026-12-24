package ihcam.app

import android.content.Context

/** The server this phone belongs to. Holds no secret: the key is in the key store. */
class Pairing private constructor(val host: String, val pin: String, val device: String) {
    companion object {
        private fun file(context: Context) = context.getSharedPreferences("pairing", Context.MODE_PRIVATE)

        fun load(context: Context): Pairing? = file(context).run {
            Pairing(getString("host", null) ?: return null, getString("pin", null) ?: return null, getString("device", null) ?: return null)
        }

        fun save(context: Context, host: String, pin: String, device: String) {
            file(context).edit().putString("host", host).putString("pin", pin).putString("device", device).apply()
        }

        fun clear(context: Context) = file(context).edit().clear().apply()
    }
}
