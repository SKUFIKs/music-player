package app.music.data.local

import com.russhwolf.settings.Settings
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class KeyValueStorageTest {
    private class MemorySettings : Settings {
        private val values = mutableMapOf<String, Any>()

        override val keys: Set<String> get() = values.keys
        override val size: Int get() = values.size
        override fun clear() = values.clear()
        override fun remove(key: String) { values.remove(key) }
        override fun hasKey(key: String): Boolean = values.containsKey(key)
        override fun putInt(key: String, value: Int) { values[key] = value }
        override fun getInt(key: String, defaultValue: Int): Int = values[key] as? Int ?: defaultValue
        override fun getIntOrNull(key: String): Int? = values[key] as? Int
        override fun putLong(key: String, value: Long) { values[key] = value }
        override fun getLong(key: String, defaultValue: Long): Long = values[key] as? Long ?: defaultValue
        override fun getLongOrNull(key: String): Long? = values[key] as? Long
        override fun putString(key: String, value: String) { values[key] = value }
        override fun getString(key: String, defaultValue: String): String = values[key] as? String ?: defaultValue
        override fun getStringOrNull(key: String): String? = values[key] as? String
        override fun putFloat(key: String, value: Float) { values[key] = value }
        override fun getFloat(key: String, defaultValue: Float): Float = values[key] as? Float ?: defaultValue
        override fun getFloatOrNull(key: String): Float? = values[key] as? Float
        override fun putDouble(key: String, value: Double) { values[key] = value }
        override fun getDouble(key: String, defaultValue: Double): Double = values[key] as? Double ?: defaultValue
        override fun getDoubleOrNull(key: String): Double? = values[key] as? Double
        override fun putBoolean(key: String, value: Boolean) { values[key] = value }
        override fun getBoolean(key: String, defaultValue: Boolean): Boolean = values[key] as? Boolean ?: defaultValue
        override fun getBooleanOrNull(key: String): Boolean? = values[key] as? Boolean
    }

    private class FakeCipher : StringCipher {
        override fun encrypt(plainText: String): String =
            plainText.toByteArray().joinToString(".") { (it.toInt() and 0xff).toString() }

        override fun decrypt(cipherText: String): String =
            cipherText.split('.').map { it.toInt().toByte() }.toByteArray().decodeToString()
    }

    @Test
    fun encryptsOnlySensitiveStringsAndDecryptsTransparently() {
        val settings = MemorySettings()
        val storage = SettingsKeyValueStorage(settings, FakeCipher())

        storage.putString("auth.access_token", "access-secret")
        storage.putString("auth.refresh_token", "refresh-secret")
        storage.putString("settings.proxy.password", "proxy-secret")
        storage.putString("settings.server_url", "https://music.example")

        assertEquals("access-secret", storage.getString("auth.access_token"))
        assertEquals("refresh-secret", storage.getString("auth.refresh_token"))
        assertEquals("proxy-secret", storage.getString("settings.proxy.password"))
        assertEquals("https://music.example", storage.getString("settings.server_url"))

        val rawAccess = settings.getString("auth.access_token", "")
        val rawProxy = settings.getString("settings.proxy.password", "")
        assertTrue(rawAccess.startsWith(SettingsKeyValueStorage.ENCRYPTED_PREFIX))
        assertTrue(rawProxy.startsWith(SettingsKeyValueStorage.ENCRYPTED_PREFIX))
        assertFalse(rawAccess.contains("access-secret"))
        assertFalse(rawProxy.contains("proxy-secret"))
        assertEquals("https://music.example", settings.getString("settings.server_url", ""))
    }

    @Test
    fun readsLegacyPlaintextAndDropsCorruptedCiphertext() {
        val settings = MemorySettings()
        settings.putString("auth.refresh_token", "legacy-plain-token")
        val storage = SettingsKeyValueStorage(settings, FakeCipher())

        assertEquals("legacy-plain-token", storage.getString("auth.refresh_token"))

        settings.putString(
            "auth.refresh_token",
            SettingsKeyValueStorage.ENCRYPTED_PREFIX + "not-a-valid-payload",
        )
        assertNull(storage.getString("auth.refresh_token"))
        assertFalse(settings.hasKey("auth.refresh_token"))
    }

    @Test
    fun refusesToPersistSensitiveValuesWithoutCipher() {
        val storage = SettingsKeyValueStorage(MemorySettings())
        assertFailsWith<IllegalArgumentException> {
            storage.putString("auth.access_token", "secret")
        }
        storage.putString("settings.server_url", "https://music.example")
        assertEquals("https://music.example", storage.getString("settings.server_url"))
    }
}
