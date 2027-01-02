package app.music.ui

import app.music.domain.ApiException
import app.music.domain.AuthenticationExpiredException
import app.music.domain.PlaybackState
import app.music.domain.ProxyConfig
import app.music.domain.ProxyType
import kotlin.math.roundToLong

const val DEFAULT_SERVER_URL = "http://10.0.2.2:18080"
const val PLAYLIST_TITLE_MAX_LENGTH = 200

private val SERVER_URL_REGEX = Regex(
    """^https?://(\[[0-9a-fA-F:]+\]|[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?)(?::(\d{1,5}))?(?:/[^\s?#]*)?$""",
    RegexOption.IGNORE_CASE,
)

fun normalizeServerUrl(raw: String): String = raw.trim().trimEnd('/')

fun validateServerUrl(raw: String, strings: AppStrings = RussianStrings): String? {
    val value = raw.trim()
    if (value.isEmpty()) return strings.validation.serverUrlEmpty
    if (value.any { it.isWhitespace() }) return strings.validation.serverUrlSpaces
    if (!value.startsWith("http://", ignoreCase = true) &&
        !value.startsWith("https://", ignoreCase = true)
    ) {
        return strings.validation.serverUrlScheme
    }
    val match = SERVER_URL_REGEX.matchEntire(value)
        ?: return strings.validation.serverUrlFormat
    val portText = match.groupValues[2]
    if (portText.isNotEmpty()) {
        val port = portText.toIntOrNull()
        if (port == null || port !in 1..65535) {
            return strings.validation.serverUrlPort
        }
    }
    return null
}

fun validateAuthInput(
    mode: AuthMode,
    username: String,
    password: String,
    inviteCode: String,
    strings: AppStrings = RussianStrings,
): String? {
    if (username.isBlank()) return strings.validation.usernameRequired
    if (password.isBlank()) return strings.validation.passwordRequired
    if (mode == AuthMode.REGISTER && inviteCode.isBlank()) return strings.validation.inviteRequired
    return null
}

fun defaultPortFor(type: ProxyType): String = when (type) {
    ProxyType.NONE -> ""
    ProxyType.HTTP -> "8080"
    ProxyType.SOCKS5 -> "1080"
}

fun parseProxyPort(raw: String): Int? =
    raw.trim().toIntOrNull()?.takeIf { it in 1..65535 }

fun validateSettingsDraft(
    draft: SettingsDraft,
    strings: AppStrings = RussianStrings,
): String? {
    validateServerUrl(draft.serverUrl, strings)?.let { return it }
    if (draft.proxyType == ProxyType.NONE) return null
    val port = parseProxyPort(draft.proxyPort) ?: -1
    return ProxyConfig(
        type = draft.proxyType,
        host = draft.proxyHost.trim(),
        port = port,
        username = draft.proxyUsername.trim(),
        password = draft.proxyPassword,
    ).validationError()
}

fun buildProxyConfig(draft: SettingsDraft): ProxyConfig {
    val parsedPort = draft.proxyPort.trim().toIntOrNull()?.takeIf { it in 1..65535 } ?: 0
    return ProxyConfig(
        type = draft.proxyType,
        host = draft.proxyHost.trim(),
        port = parsedPort,
        username = draft.proxyUsername.trim(),
        password = draft.proxyPassword,
    )
}

fun settingsDraftFrom(
    serverUrl: String,
    proxyConfig: ProxyConfig,
): SettingsDraft = SettingsDraft(
    serverUrl = serverUrl.takeIf { it.isNotBlank() } ?: DEFAULT_SERVER_URL,
    proxyType = proxyConfig.type,
    proxyHost = proxyConfig.host,
    proxyPort = proxyConfig.port.takeIf { it in 1..65535 }?.toString().orEmpty(),
    proxyUsername = proxyConfig.username,
    proxyPassword = proxyConfig.password,
)

fun formatDuration(totalSeconds: Int): String {
    val safeSeconds = totalSeconds.coerceAtLeast(0)
    val minutes = safeSeconds / 60
    val seconds = safeSeconds % 60
    return "$minutes:${seconds.toString().padStart(2, '0')}"
}

fun formatTimeMs(positionMs: Long): String {
    val seconds = (positionMs.coerceAtLeast(0L) / 1000L)
        .coerceAtMost(Int.MAX_VALUE.toLong())
        .toInt()
    return formatDuration(seconds)
}

fun clampSeekPosition(positionMs: Long, durationMs: Long): Long =
    if (durationMs <= 0L) 0L else positionMs.coerceIn(0L, durationMs)

fun progressFraction(positionMs: Long, durationMs: Long): Float {
    if (durationMs <= 0L) return 0f
    return (positionMs.toDouble() / durationMs.toDouble()).coerceIn(0.0, 1.0).toFloat()
}

fun seekPositionForFraction(fraction: Float, durationMs: Long): Long {
    if (durationMs <= 0L) return 0L
    val target = fraction.coerceIn(0f, 1f).toDouble() * durationMs.toDouble()
    return target.roundToLong().coerceIn(0L, durationMs)
}

fun toggleReaction(currentReaction: Int, requestedReaction: Int): Int {
    val requested = when {
        requestedReaction > 0 -> 1
        requestedReaction < 0 -> -1
        else -> 0
    }
    return if (requested != 0 && currentReaction == requested) 0 else requested
}

fun isAuthenticationExpired(error: Throwable): Boolean =
    error is AuthenticationExpiredException || (error is ApiException && error.statusCode == 401)

fun errorMessageFor(
    error: Throwable,
    fallback: String = RussianStrings.validation.requestFailed,
): String = error.message?.trim()?.takeIf { it.isNotEmpty() } ?: fallback

fun validatePlaylistTitle(raw: String, strings: AppStrings = RussianStrings): String? {
    val title = raw.trim()
    if (title.isEmpty()) return strings.validation.playlistTitleRequired
    if (title.length > PLAYLIST_TITLE_MAX_LENGTH) {
        return strings.validation.playlistTitleTooLong(PLAYLIST_TITLE_MAX_LENGTH)
    }
    return null
}

fun remainingQueueCount(playback: PlaybackState): Int {
    val size = when {
        playback.queueItems.isNotEmpty() -> playback.queueItems.size
        playback.queue.isNotEmpty() -> playback.queue.size
        else -> return 0
    }
    return (size - 1 - playback.currentIndex).coerceAtLeast(0)
}

enum class LyricsContentMode {
    LOADING,
    ERROR,
    UNAVAILABLE,
    INSTRUMENTAL,
    SYNCED,
    PLAIN,
    EMPTY,
}

fun lyricsContentMode(state: LyricsUiState): LyricsContentMode = when {
    state.isLoading -> LyricsContentMode.LOADING
    state.error != null && state.trackId == null -> LyricsContentMode.UNAVAILABLE
    state.error != null -> LyricsContentMode.ERROR
    state.lyrics?.instrumental == true -> LyricsContentMode.INSTRUMENTAL
    state.parsedLines.isNotEmpty() -> LyricsContentMode.SYNCED
    !state.lyrics?.plainLyrics.isNullOrBlank() -> LyricsContentMode.PLAIN
    else -> LyricsContentMode.EMPTY
}
