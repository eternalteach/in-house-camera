package ihcam.core

import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class RulesTest {
    @Test
    fun `reconnects after 1, 2, 4, 8, 16 and then every 30 seconds`() {
        val b = Backoff()
        assertEquals(listOf(1, 2, 4, 8, 16, 30, 30, 30), List(8) { b.next() })
        b.reset()
        assertEquals(1, b.next())
    }

    @Test
    fun `the pin is the SHA-256 of the public key in base64url`() {
        // echo -n abc | sha256sum = ba7816bf 8f01cfea 414140de 5dae2223 b00361a3 96177a9c b410ff61 f20015ad (FIPS 180-2)
        val pin = "ungWv48Bz-pBQUDeXa4iI7ADYaOWF3qctBD_YfIAFa0"
        assertTrue(Pin.matches(pin, "abc".toByteArray()))
        assertFalse(Pin.matches(pin, "abd".toByteArray()))
        assertFalse(Pin.matches("", "abc".toByteArray()))
        assertFalse(Pin.matches("$pin=", "abc".toByteArray()))
    }

    @Test
    fun `signs the same text that the server checks`() {
        // Message() in server/internal/device/device.go
        val expected = "ihcam1\n/api/v1/device/whip\nd1\nn1\nungWv48Bz-pBQUDeXa4iI7ADYaOWF3qctBD_YfIAFa0"
        assertContentEquals(expected.toByteArray(), Signing.message("/api/v1/device/whip", "d1", "n1", "abc".toByteArray()))
    }
}

class PreviewTimerTest {
    private var now = 0L
    private val timer = PreviewTimer { now }

    private fun at(seconds: Double, act: () -> Unit = {}) {
        now = (seconds * 1000).toLong()
        act()
    }

    @Test
    fun `the screen goes off after 15 seconds`() {
        timer.show()
        at(14.9)
        assertFalse(timer.shouldTurnOff())
        assertEquals(100, timer.millisLeft())
        at(15.0)
        assertTrue(timer.shouldTurnOff())
    }

    @Test
    fun `a touch or switching the screen on starts another 15 seconds`() {
        timer.show()
        at(10.0) { timer.show() }
        at(24.9)
        assertFalse(timer.shouldTurnOff())
        at(25.0)
        assertTrue(timer.shouldTurnOff())
        at(100.0) { timer.show() }
        assertFalse(timer.shouldTurnOff())
    }

    @Test
    fun `the time can be changed by the server`() {
        timer.seconds = 30
        timer.show()
        at(29.0)
        assertFalse(timer.shouldTurnOff())
        at(30.0)
        assertTrue(timer.shouldTurnOff())
        timer.seconds = 0 // nonsense keeps the screen usable
        timer.show()
        assertFalse(timer.shouldTurnOff())
    }

    @Test
    fun `holding the button keeps the screen on, but not longer than 5 minutes`() {
        timer.show()
        at(5.0) { timer.hold(true) }
        at(200.0)
        assertFalse(timer.shouldTurnOff())
        at(210.0) { timer.hold(false) } // another 15 seconds from here
        at(224.0)
        assertFalse(timer.shouldTurnOff())
        at(225.0)
        assertTrue(timer.shouldTurnOff())

        at(1000.0) { timer.hold(true) }
        at(1299.0)
        assertFalse(timer.shouldTurnOff())
        at(1300.0)
        assertTrue(timer.shouldTurnOff())
    }
}
