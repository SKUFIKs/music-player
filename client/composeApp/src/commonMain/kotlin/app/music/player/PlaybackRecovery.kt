package app.music.player

/**
 * Whether an HTTP failure from the audio CDN means the resolved URL is stale
 * or forbidden and should be replaced by another progressive candidate.
 */
internal fun shouldTryAnotherAudioStream(httpStatus: Int?): Boolean =
    httpStatus == 403 || httpStatus == 410

private val transientPlaybackHttpStatuses = setOf(401, 408, 429)

internal fun isTransientPlaybackStatus(httpStatus: Int?): Boolean =
    httpStatus != null && (
        httpStatus in 500..599 ||
            httpStatus in transientPlaybackHttpStatuses
        )

private fun isTransientNetworkErrorCode(errorCodeName: String): Boolean {
    val code = errorCodeName.uppercase()
    return code.contains("NETWORK_CONNECTION") ||
        code.contains("NETWORK_TIMEOUT") ||
        code.contains("IO_UNSPECIFIED") ||
        code.contains("TIMEOUT")
}

internal fun isTransientPlaybackError(httpStatus: Int?, errorCodeName: String): Boolean =
    isTransientPlaybackStatus(httpStatus) ||
        (httpStatus == null && isTransientNetworkErrorCode(errorCodeName))

/**
 * Stale media URLs (403/410) are replaced by a fresh resolve. Transient server
 * and auth errors are retried with a short backoff because a seek can overlap
 * another refresh/relay attempt on the backend.
 */
internal fun shouldRecoverPlaybackError(httpStatus: Int?, errorCodeName: String): Boolean =
    shouldTryAnotherAudioStream(httpStatus) ||
        isTransientPlaybackError(httpStatus, errorCodeName)

internal fun maxFreshRecoveryAttempts(httpStatus: Int?, errorCodeName: String): Int =
    if (isTransientPlaybackError(httpStatus, errorCodeName)) 2 else 1

internal fun playbackRecoveryDelayMs(
    httpStatus: Int?,
    errorCodeName: String,
    attempt: Int,
): Long {
    if (!isTransientPlaybackError(httpStatus, errorCodeName)) return 0L
    return when (attempt.coerceAtLeast(1)) {
        1 -> 300L
        2 -> 800L
        else -> 1_500L
    }
}

/**
 * Returns the next fallback index, or null when the current item is last.
 */
internal fun nextAudioCandidateIndex(candidateCount: Int, currentIndex: Int): Int? {
    val next = currentIndex + 1
    return if (next in 0 until candidateCount) next else null
}

/**
 * User-facing playback error: includes PlaybackException.errorCodeName, HTTP
 * status when available and a brief localized reason instead of raw
 * "Source error" text or signed media URLs.
 */
internal fun formatPlaybackErrorMessage(errorCodeName: String, httpStatus: Int?): String {
    val code = errorCodeName.trim().ifEmpty { "PLAYBACK_ERROR" }
    val reason = when {
        httpStatus == 403 -> "Доступ к аудиопотоку запрещён"
        httpStatus == 410 -> "Аудиопоток устарел"
        httpStatus == 404 -> "Аудиопоток не найден"
        httpStatus == 401 -> "Требуется обновить сессию"
        httpStatus == 429 -> "Источник временно ограничил запросы"
        httpStatus != null && httpStatus in 500..599 ->
            "Источник временно недоступен"
        httpStatus != null -> "Источник ответил HTTP $httpStatus"
        errorCodeName.contains("TIMEOUT", ignoreCase = true) ->
            "Таймаут подключения к аудиопотоку"
        errorCodeName.contains("NETWORK_CONNECTION_FAILED", ignoreCase = true) ->
            "Нет соединения с аудиоисточником"
        errorCodeName.contains("CLEARTEXT", ignoreCase = true) ->
            "HTTP-соединение запрещено"
        errorCodeName.contains("DECOD", ignoreCase = true) ->
            "Ошибка декодирования аудио"
        errorCodeName.contains("FILE_NOT_FOUND", ignoreCase = true) ->
            "Аудиопоток не найден"
        else -> "Не удалось воспроизвести аудиопоток"
    }
    return buildList {
        add(code)
        if (httpStatus != null) add("HTTP $httpStatus")
        add(reason)
    }.joinToString(" · ")
}
