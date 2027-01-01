package app.music.domain

import io.ktor.http.Url

/**
 * Compares scheme, host and effective port. Paths, trailing slashes and host
 * casing do not affect token eligibility; changing any origin component does.
 */
fun sameServerOrigin(firstUrl: String, secondUrl: String): Boolean {
    val first = originKey(firstUrl)
    val second = originKey(secondUrl)
    if (first != null && second != null) return first == second
    return firstUrl.trim().trimEnd('/').equals(secondUrl.trim().trimEnd('/'), ignoreCase = true)
}

private fun originKey(raw: String): Triple<String, String, Int>? {
    val trimmed = raw.trim().trimEnd('/')
    if (trimmed.isEmpty()) return null
    return runCatching {
        val url = Url(trimmed)
        val scheme = url.protocol.name.lowercase()
        val host = url.host.lowercase()
        if ((scheme != "http" && scheme != "https") || host.isBlank()) {
            null
        } else {
            Triple(scheme, host, url.port)
        }
    }.getOrNull()
}
