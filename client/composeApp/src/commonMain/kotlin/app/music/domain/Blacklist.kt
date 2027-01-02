package app.music.domain

private val NON_WORD_REGEX = Regex("""[^\p{L}\p{N}]+""")

private val SONG_KEY_NOISE_WORDS = setOf(
    "official",
    "video",
    "audio",
    "lyrics",
    "lyric",
    "hd",
    "4k",
    "remastered",
    "remaster",
    "radio",
    "edit",
    "version",
    "feat",
    "ft",
    "prod",
)

/**
 * Stable artist identifier used by the local blacklist. It mirrors the
 * normalized artist component used by recommendation song keys.
 */
fun normalizeArtistId(artist: String): String =
    normalizedTokens(stripBracketedContent(artist))
        .distinct()
        .sorted()
        .joinToString(" ")

/**
 * Metadata-only recommendation variants such as "(Official Audio)" or
 * "[Radio Edit]" must resolve to the same blacklist key as the original track.
 */
fun normalizeSongKey(artist: String, title: String): String {
    val artistKey = normalizedTokens(stripBracketedContent(artist))
        .filterNot { it in SONG_KEY_NOISE_WORDS }
        .distinct()
        .sorted()
        .joinToString(" ")
    val titleKey = normalizedTokens(stripBracketedContent(title))
        .filterNot { it in SONG_KEY_NOISE_WORDS }
        .distinct()
        .sorted()
        .joinToString(" ")
    if (artistKey.isEmpty() && titleKey.isEmpty()) return ""
    return "$artistKey|$titleKey"
}

private fun stripBracketedContent(value: String): String {
    var current = value
    while (true) {
        val stripped = stripFirstBracketedGroup(current)
        if (stripped == current) return current
        current = stripped
    }
}

private fun stripFirstBracketedGroup(value: String): String {
    for (start in value.indices) {
        val close = when (value[start]) {
            '(' -> ')'
            '[' -> ']'
            '{' -> '}'
            else -> continue
        }
        val open = value[start]
        var depth = 0
        for (index in start until value.length) {
            when (value[index]) {
                open -> depth++
                close -> {
                    depth--
                    if (depth == 0) {
                        return value.removeRange(start, index + 1)
                    }
                }
            }
        }
    }
    return value
}

private fun normalizedTokens(value: String): List<String> =
    value
        .lowercase()
        .replace(NON_WORD_REGEX, " ")
        .split(' ')
        .filter(String::isNotBlank)
