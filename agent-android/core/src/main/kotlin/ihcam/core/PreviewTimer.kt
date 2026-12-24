package ihcam.core

/**
 * Decides when the screen goes off: the picture shows for 15 seconds each time
 * somebody opens the app, switches the screen on or touches it. Filming goes
 * on either way. [clock] gives milliseconds that never jump back.
 */
public class PreviewTimer(private val clock: () -> Long) {
    /** How long the picture shows. The server can change it. */
    public var seconds: Int = DEFAULT_SECONDS
        set(value) {
            field = if (value in 5..600) value else DEFAULT_SECONDS
        }

    private var offAt = 0L

    public fun show() {
        offAt = clock() + seconds * 1000L
    }

    /** Keeps the screen on while the button is held, for aiming the camera. */
    public fun hold(held: Boolean) {
        if (held) offAt = clock() + LONGEST_HOLD_MILLIS else show()
    }

    public fun millisLeft(): Long = maxOf(0, offAt - clock())

    public fun shouldTurnOff(): Boolean = millisLeft() == 0L

    private companion object {
        const val DEFAULT_SECONDS = 15
        const val LONGEST_HOLD_MILLIS = 5 * 60 * 1000L
    }
}
