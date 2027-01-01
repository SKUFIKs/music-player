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

class SettingsKeyValueStorage(
    private val settings: Settings,
) : KeyValueStorage {
    override fun getString(key: String, defaultValue: String?): String? =
        if (settings.hasKey(key)) {
            settings.getString(key, defaultValue ?: "")
        } else {
            defaultValue
        }

    override fun putString(key: String, value: String) {
        settings.putString(key, value)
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
}
