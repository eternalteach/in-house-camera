package ihcam.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class PairingLinkTest {
    private val pin = "A".repeat(43)

    @Test
    fun `reads what the server puts into the QR code`() {
        // Go's url.Values sorts the names and writes ':' as %3A.
        val link = PairingLink.parse("ihcam://pair?code=ABC123&host=192.168.0.20%3A8443&pin=$pin&v=1")
        assertEquals(PairingLink("192.168.0.20:8443", pin, "ABC123"), link)
    }

    @Test
    fun `refuses other codes`() {
        val good = mapOf("v" to "1", "host" to "192.168.0.20%3A8443", "pin" to pin, "code" to "ABC")
        fun build(m: Map<String, String?>) = "ihcam://pair?" + m.filterValues { it != null }.map { "${it.key}=${it.value}" }.joinToString("&")
        for ((key, value) in listOf(
            "v" to "2", "v" to null, "pin" to null, "pin" to "", "pin" to "short", "host" to null, "host" to "", "code" to null, "code" to "",
            "host" to "192.168.0.20", "host" to "evil.example%2Fx%3A1", "host" to "a%40b%3A8443", "host" to "192.168.0.20%3A99999",
        )) {
            assertNull(PairingLink.parse(build(good + (key to value))), "$key=$value")
        }
        for (text in listOf("", "https://example.com", "ihcam://other?v=1", "ihcam:pair", "otpauth://totp/x?secret=A", "ihcam://pair", "%%%")) {
            assertNull(PairingLink.parse(text), text)
        }
    }
}
