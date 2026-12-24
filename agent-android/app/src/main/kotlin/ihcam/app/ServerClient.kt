package ihcam.app

import android.annotation.SuppressLint
import ihcam.core.Pin
import ihcam.core.Signing
import org.json.JSONObject
import java.io.IOException
import java.net.URL
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import java.util.Base64
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLException
import javax.net.ssl.X509TrustManager

/** The server answered, but with an error. */
class Refused(val status: Int, val code: String) : IOException("$status $code")

/** Something else than the paired server answered. */
class WrongServer(cause: Throwable) : IOException("wrong server", cause)

class Health(val battery: Int, val charging: Boolean, val temperature: Double)

class Orders(val enabled: Boolean, val previewSeconds: Int)

/** Talks to the one server whose key the QR code named (design 5.3). Blocks. */
class ServerClient(private val host: String, pin: String) {
    private val sockets = SSLContext.getInstance("TLSv1.3").apply { init(null, arrayOf(PinnedServer(pin)), null) }.socketFactory

    /** Registers this phone and returns its id. */
    fun pair(code: String, name: String, publicKey: ByteArray): String {
        val body = JSONObject().put("code", code).put("name", name).put("public_key", encode(publicKey))
        return JSONObject(post("/device/pair", body.toString().toByteArray(), JSON)).getString("device_id")
    }

    /** Offers video and returns the answer of the server. */
    fun publish(device: String, offer: String): String = signed("/device/whip", device, offer.toByteArray(), "application/sdp")

    fun heartbeat(device: String, health: Health): Orders {
        val body = JSONObject().put("battery", health.battery).put("charging", health.charging).put("temperature", health.temperature)
        val answer = JSONObject(signed("/device/heartbeat", device, body.toString().toByteArray(), JSON))
        return Orders(answer.getBoolean("enabled"), answer.getInt("preview_seconds"))
    }

    private fun signed(path: String, device: String, body: ByteArray, type: String): String {
        val question = JSONObject().put("device_id", device).toString().toByteArray()
        val nonce = JSONObject(post("/device/challenge", question, JSON)).getString("nonce")
        val signature = DeviceKey.sign(Signing.message(API + path, device, nonce, body))
        return post(path, body, type, mapOf("X-Device" to device, "X-Nonce" to nonce, "X-Signature" to encode(signature)))
    }

    private fun post(path: String, body: ByteArray, type: String, headers: Map<String, String> = emptyMap()): String {
        val connection = URL("https://$host$API$path").openConnection() as HttpsURLConnection
        try {
            connection.sslSocketFactory = sockets
            // The key says who the server is, so its name does not matter.
            connection.setHostnameVerifier { _, _ -> true }
            connection.connectTimeout = 5000
            connection.readTimeout = 10_000
            connection.instanceFollowRedirects = false
            connection.requestMethod = "POST"
            connection.doOutput = true
            connection.setRequestProperty("Content-Type", type)
            headers.forEach(connection::setRequestProperty)
            connection.outputStream.use { it.write(body) }
            val status = connection.responseCode
            if (status in 200..299) return connection.inputStream.use { it.readBytes().decodeToString() }
            val text = connection.errorStream?.use { it.readBytes().decodeToString() } ?: ""
            throw Refused(status, if (text.startsWith("{")) JSONObject(text).optString("error") else "")
        } catch (e: SSLException) {
            if (generateSequence<Throwable>(e) { it.cause }.any { it is CertificateException }) throw WrongServer(e)
            throw e
        } finally {
            connection.disconnect()
        }
    }

    private fun encode(bytes: ByteArray) = Base64.getEncoder().encodeToString(bytes)

    @SuppressLint("CustomX509TrustManager") // stricter than the default: one key only
    private class PinnedServer(private val pin: String) : X509TrustManager {
        override fun checkServerTrusted(chain: Array<X509Certificate>, authType: String) {
            if (chain.isEmpty() || !Pin.matches(pin, chain[0].publicKey.encoded)) throw CertificateException("another server key")
        }

        override fun checkClientTrusted(chain: Array<X509Certificate>, authType: String) = throw CertificateException("not a server")

        override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
    }

    private companion object {
        const val API = "/api/v1"
        const val JSON = "application/json"
    }
}
