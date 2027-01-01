package app.music.domain

import kotlinx.coroutines.flow.StateFlow

enum class ProxyType {
    NONE,
    HTTP,
    SOCKS5,
}

data class ProxyConfig(
    val type: ProxyType = ProxyType.NONE,
    val host: String = "",
    val port: Int = 0,
    val username: String = "",
    val password: String = "",
) {
    /**
     * Returns a user-facing validation error, or null when the config is usable.
     */
    fun validationError(): String? {
        if (type == ProxyType.NONE) return null
        if (host.isBlank()) return "Укажите хост прокси"
        if (port !in 1..65535) return "Порт прокси должен быть от 1 до 65535"
        return null
    }

    val isValid: Boolean
        get() = validationError() == null
}

/**
 * Single source of truth for proxy settings shared by the extractor, player and API.
 */
interface ProxyConfigProvider {
    val proxyConfig: StateFlow<ProxyConfig>
    fun updateProxyConfig(config: ProxyConfig)
}
