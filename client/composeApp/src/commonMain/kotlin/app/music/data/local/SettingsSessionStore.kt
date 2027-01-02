package app.music.data.local

import app.music.domain.AuthTokens
import app.music.domain.AppLanguage
import app.music.domain.AppThemeMode
import app.music.domain.ProxyConfig
import app.music.domain.ProxyConfigProvider
import app.music.domain.ProxyType
import app.music.domain.SettingsRepository
import app.music.domain.User
import app.music.domain.sameServerOrigin
import kotlinx.serialization.json.Json

class SettingsSessionStore(
    private val storage: KeyValueStorage,
    private val proxyConfigProvider: ProxyConfigProvider? = null,
) : SettingsRepository {

    init {
        val storedProxy = proxyConfig()
        if (storedProxy.isValid && proxyConfigProvider != null &&
            proxyConfigProvider.proxyConfig.value != storedProxy
        ) {
            proxyConfigProvider.updateProxyConfig(storedProxy)
        }
    }

    override fun serverUrl(): String =
        normalizeServerUrl(storage.getString(KEY_SERVER_URL))

    override fun setServerUrl(url: String) {
        val previousUrl = serverUrl()
        val normalizedUrl = normalizeServerUrl(url)
        storage.putString(KEY_SERVER_URL, normalizedUrl)
        if (!sameServerOrigin(previousUrl, normalizedUrl)) {
            clearSession()
        }
    }

    override fun proxyConfig(): ProxyConfig {
        val typeName = storage.getString(KEY_PROXY_TYPE, ProxyType.NONE.name)
        val type = runCatching { ProxyType.valueOf(typeName ?: ProxyType.NONE.name) }
            .getOrDefault(ProxyType.NONE)
        return ProxyConfig(
            type = type,
            host = storage.getString(KEY_PROXY_HOST, "").orEmpty(),
            port = storage.getInt(KEY_PROXY_PORT, 0),
            username = storage.getString(KEY_PROXY_USERNAME, "").orEmpty(),
            password = storage.getString(KEY_PROXY_PASSWORD, "").orEmpty(),
        )
    }

    override fun setProxyConfig(config: ProxyConfig) {
        val error = config.validationError()
        require(error == null) { error ?: "Некорректная настройка прокси" }
        val normalized = config.copy(host = config.host.trim())
        storage.putString(KEY_PROXY_TYPE, normalized.type.name)
        storage.putString(KEY_PROXY_HOST, normalized.host)
        storage.putInt(KEY_PROXY_PORT, normalized.port)
        storage.putString(KEY_PROXY_USERNAME, normalized.username)
        storage.putString(KEY_PROXY_PASSWORD, normalized.password)
        proxyConfigProvider?.updateProxyConfig(normalized)
    }

    override fun language(): AppLanguage =
        AppLanguage.fromStorage(storage.getString(KEY_LANGUAGE))

    override fun setLanguage(language: AppLanguage) {
        storage.putString(KEY_LANGUAGE, language.storageValue)
    }

    override fun themeMode(): AppThemeMode {
        val stored = storage.getString(KEY_THEME_MODE, AppThemeMode.SYSTEM.name)
        return runCatching { AppThemeMode.valueOf(stored ?: AppThemeMode.SYSTEM.name) }
            .getOrDefault(AppThemeMode.SYSTEM)
    }

    override fun setThemeMode(mode: AppThemeMode) {
        storage.putString(KEY_THEME_MODE, mode.name)
    }

    fun accessToken(): String? =
        storage.getString(KEY_ACCESS_TOKEN)?.takeIf(String::isNotBlank)

    fun refreshToken(): String? =
        storage.getString(KEY_REFRESH_TOKEN)?.takeIf(String::isNotBlank)

    fun saveTokens(accessToken: String, refreshToken: String) {
        storage.putString(KEY_ACCESS_TOKEN, accessToken)
        storage.putString(KEY_REFRESH_TOKEN, refreshToken)
    }

    fun saveTokens(tokens: AuthTokens) {
        saveTokens(tokens.accessToken, tokens.refreshToken)
    }

    fun saveUser(user: User) {
        storage.putString(KEY_USER_PROFILE, userJson.encodeToString(User.serializer(), user))
    }

    fun cachedUser(): User? {
        val raw = storage.getString(KEY_USER_PROFILE)?.takeIf(String::isNotBlank) ?: return null
        return runCatching {
            userJson.decodeFromString(User.serializer(), raw)
        }.getOrNull()
    }

    fun clearSession() {
        storage.remove(KEY_ACCESS_TOKEN)
        storage.remove(KEY_REFRESH_TOKEN)
        storage.remove(KEY_USER_PROFILE)
    }

    fun isLoggedIn(): Boolean =
        accessToken() != null && refreshToken() != null

    companion object {
        const val DEFAULT_SERVER_URL = "http://10.0.2.2:18080"

        private const val KEY_ACCESS_TOKEN = "auth.access_token"
        private const val KEY_REFRESH_TOKEN = "auth.refresh_token"
        private const val KEY_USER_PROFILE = "auth.user_profile"
        private val userJson = Json {
            ignoreUnknownKeys = true
            encodeDefaults = true
        }
        private const val KEY_SERVER_URL = "settings.server_url"
        private const val KEY_PROXY_TYPE = "settings.proxy.type"
        private const val KEY_PROXY_HOST = "settings.proxy.host"
        private const val KEY_PROXY_PORT = "settings.proxy.port"
        private const val KEY_PROXY_USERNAME = "settings.proxy.username"
        private const val KEY_PROXY_PASSWORD = "settings.proxy.password"
        private const val KEY_LANGUAGE = "settings.language"
        private const val KEY_THEME_MODE = "settings.theme_mode"

        fun normalizeServerUrl(raw: String?): String {
            val trimmed = raw?.trim().orEmpty()
            if (trimmed.isEmpty()) return DEFAULT_SERVER_URL
            val withoutTrailing = trimmed.trimEnd('/')
            return if (withoutTrailing.isEmpty() ||
                withoutTrailing == "http:" ||
                withoutTrailing == "https:"
            ) {
                trimmed
            } else {
                withoutTrailing
            }
        }
    }
}
