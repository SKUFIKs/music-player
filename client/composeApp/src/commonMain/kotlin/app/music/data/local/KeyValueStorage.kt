package app.music.data.local

import com.russhwolf.settings.Settings

/**
 * Minimal key-value abstraction so settings and tokens can be tested without
 * Android APIs and persisted with multiplatform-settings on device.
 */
interface KeyValueStorage {
    fun getString(key: String, defaultValue: String? = null): String?
    fun putString(key: String, value: String)
    fun getBoolean(key: String, defaultValue: Boolean = false): Boolean
    fun putBoolean(key: String, value: Boolean)
    fun getInt(key: String, defaultValue: Int = 0): Int
    fun putInt(key: String, value: Int)
    fun remove(key: String)
}

/** Encrypts sensitive string values before they are persisted. */
interface StringCipher {
    fun encrypt(plainText: String): String
    fun decrypt(cipherText: String): String
}

class SettingsKeyValueStorage(
    private val settings: Settings,
    private val cipher: StringCipher? = null,
) : KeyValueStorage {
    override fun getString(key: String, defaultValue: String?): String? {
        if (!settings.hasKey(key)) return defaultValue
        val raw = settings.getString(key, defaultValue ?: "")
        if (key !in SENSITIVE_KEYS || !raw.startsWith(ENCRYPTED_PREFIX)) {
            return raw
        }
        val encrypted = raw.removePrefix(ENCRYPTED_PREFIX)
        val activeCipher = cipher
        if (activeCipher == null) {
            settings.remove(key)
            return defaultValue
        }
        return try {
            activeCipher.decrypt(encrypted)
        } catch (_: Throwable) {
            // A restored backup or rotated Keystore key cannot decrypt old data.
            // Drop only the unreadable value so the user can authenticate again.
            settings.remove(key)
            defaultValue
        }
    }

    override fun putString(key: String, value: String) {
        if (key in SENSITIVE_KEYS) {
            val activeCipher = requireNotNull(cipher) {
                "A StringCipher is required to persist sensitive settings"
            }
            settings.putString(key, ENCRYPTED_PREFIX + activeCipher.encrypt(value))
        } else {
            settings.putString(key, value)
        }
    }

    override fun getBoolean(key: String, defaultValue: Boolean): Boolean =
        settings.getBoolean(key, defaultValue)

    override fun putBoolean(key: String, value: Boolean) {
        settings.putBoolean(key, value)
    }

    override fun getInt(key: String, defaultValue: Int): Int =
        settings.getInt(key, defaultValue)

    override fun putInt(key: String, value: Int) {
        settings.putInt(key, value)
    }

    override fun remove(key: String) {
        settings.remove(key)
    }

    companion object {
        const val ENCRYPTED_PREFIX = "enc:v1:"

        val SENSITIVE_KEYS = setOf(
            "auth.access_token",
            "auth.refresh_token",
            "settings.proxy.password",
        )
    }
}
