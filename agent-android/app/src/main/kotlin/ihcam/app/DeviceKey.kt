package ihcam.app

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.security.keystore.StrongBoxUnavailableException
import android.util.Log
import java.io.IOException
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.PrivateKey
import java.security.Signature
import java.security.spec.ECGenParameterSpec

/** The phone was reset or its keys were cleared. Only pairing again helps. */
class KeyGone : IOException("the key of this phone is gone")

/** The key that proves which phone this is. It cannot be read out of the phone. */
object DeviceKey {
    private const val NAME = "device"
    private const val STORE = "AndroidKeyStore"

    /** Makes a new key, replacing an old one, and returns its public half. */
    fun create(): ByteArray = try {
        generate(strongBox = true)
    } catch (e: StrongBoxUnavailableException) {
        Log.i("ihcam", "no separate security chip, using the normal key store", e)
        generate(strongBox = false)
    }

    private fun generate(strongBox: Boolean): ByteArray {
        val spec = KeyGenParameterSpec.Builder(NAME, KeyProperties.PURPOSE_SIGN)
            .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
            .setDigests(KeyProperties.DIGEST_SHA256)
            .setIsStrongBoxBacked(strongBox)
            .build()
        val generator = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, STORE)
        generator.initialize(spec)
        return generator.generateKeyPair().public.encoded
    }

    fun sign(message: ByteArray): ByteArray {
        val key = KeyStore.getInstance(STORE).apply { load(null) }.getKey(NAME, null) as? PrivateKey
            ?: throw KeyGone()
        return Signature.getInstance("SHA256withECDSA").run {
            initSign(key)
            update(message)
            sign()
        }
    }

    fun delete() = KeyStore.getInstance(STORE).apply { load(null) }.deleteEntry(NAME)
}
