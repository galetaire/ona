package io.github.galetaire.ona

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import android.util.Log
import java.security.KeyStore
import java.security.SecureRandom
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * The key of the engine's opened-mail cache. It's random, and kept wrapped
 * by a key the Android Keystore holds and never lets out: copying the app's
 * files elsewhere doesn't open the cache.
 */
object Keys {
    private const val ALIAS = "ona-cache"
    private const val PREF = "cacheKey"

    @Synchronized
    fun cacheKey(context: Context): ByteArray {
        val prefs = context.getSharedPreferences("ona", Context.MODE_PRIVATE)
        val wrapper = wrappingKey()
        prefs.getString(PREF, null)?.let { stored ->
            try {
                val data = Base64.decode(stored, Base64.NO_WRAP)
                val cipher = Cipher.getInstance("AES/GCM/NoPadding")
                cipher.init(Cipher.DECRYPT_MODE, wrapper, GCMParameterSpec(128, data, 0, 12))
                return cipher.doFinal(data, 12, data.size - 12)
            } catch (e: Exception) {
                // A new key: the old cache is ignored and mail is opened again
                Log.w("ona", "The cache key couldn't be unwrapped: ${e.message}")
            }
        }
        val key = ByteArray(32).also { SecureRandom().nextBytes(it) }
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, wrapper)
        val stored = cipher.iv + cipher.doFinal(key)
        prefs.edit().putString(PREF, Base64.encodeToString(stored, Base64.NO_WRAP)).apply()
        return key
    }

    private fun wrappingKey(): SecretKey {
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (store.getKey(ALIAS, null) as? SecretKey)?.let { return it }
        val gen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        gen.init(
            KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build()
        )
        return gen.generateKey()
    }
}
