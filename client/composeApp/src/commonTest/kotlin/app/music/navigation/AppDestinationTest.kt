package app.music.navigation

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class AppDestinationTest {
    @Test
    fun navigationContainsAllRequiredSections() {
        assertEquals(
            listOf(
                AppDestination.WAVE,
                AppDestination.SEARCH,
                AppDestination.LIBRARY,
                AppDestination.ADMIN,
                AppDestination.SETTINGS,
            ),
            AppDestination.entries,
        )
        assertEquals(
            listOf("Волна", "Поиск", "Медиатека", "Админка", "Настройки"),
            AppDestination.entries.map { it.title },
        )
        assertTrue(AppDestination.entries.all { it.title.isNotBlank() })
    }
}
