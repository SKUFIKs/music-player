package app.music.domain

enum class AppLanguage(val storageValue: String) {
    RUSSIAN("ru"),
    ENGLISH("en"),
    ;

    companion object {
        fun fromStorage(value: String?): AppLanguage =
            entries.firstOrNull { it.storageValue.equals(value?.trim(), ignoreCase = true) }
                ?: RUSSIAN
    }
}

enum class AppThemeMode {
    SYSTEM,
    LIGHT,
    DARK,
}
