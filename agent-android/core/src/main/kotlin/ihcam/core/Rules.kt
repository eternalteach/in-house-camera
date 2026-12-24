package ihcam.core

import java.security.MessageDigest
import java.util.Base64

private fun sha256(data: ByteArray): String =
    Base64.getUrlEncoder().withoutPadding().encodeToString(MessageDigest.getInstance("SHA-256").digest(data))

/** Seconds to wait before each new try: 1, 2, 4 and so on up to 30. */
public class Backoff {
    private var next = 1

    public fun next(): Int = next.also { next = minOf(it * 2, 30) }

    public fun reset() {
        next = 1
    }
}

/** The server is known by its public key, so no certificate has to be installed. */
public object Pin {
    public fun matches(pin: String, publicKey: ByteArray): Boolean =
        MessageDigest.isEqual(sha256(publicKey).toByteArray(), pin.toByteArray())
}

public object Signing {
    /** The text to sign. Message() in server/internal/device/device.go builds the same one. */
    public fun message(path: String, device: String, nonce: String, body: ByteArray): ByteArray =
        listOf("ihcam1", path, device, nonce, sha256(body)).joinToString("\n").toByteArray()
}
