package ihcam.core

import java.net.URI
import java.net.URISyntaxException
import java.net.URLDecoder

/** What the QR code of the web page holds (design 5.3). */
public data class PairingLink(val host: String, val pin: String, val code: String) {
    public companion object {
        // An IPv4 address and a port: phones connect without a name service.
        private val hostForm = Regex("""\d{1,3}(\.\d{1,3}){3}:(\d{4,5})""")
        private val pinForm = Regex("[A-Za-z0-9_-]{43}")

        /** Returns null for anything that is not a pairing code of this app. */
        public fun parse(text: String): PairingLink? {
            val uri = try {
                URI(text)
            } catch (_: URISyntaxException) {
                return null // some other QR code
            }
            if (uri.scheme != "ihcam" || uri.host != "pair") return null
            val values = (uri.rawQuery ?: return null).split("&").associate {
                URLDecoder.decode(it.substringBefore("="), "UTF-8") to URLDecoder.decode(it.substringAfter("=", ""), "UTF-8")
            }
            val host = hostForm.matchEntire(values["host"] ?: "") ?: return null
            val pin = values["pin"] ?: ""
            val code = values["code"] ?: ""
            if (values["v"] != "1" || host.groupValues[2].toInt() > 65535 || !pinForm.matches(pin) || code.isEmpty()) return null
            return PairingLink(host.value, pin, code)
        }
    }
}
