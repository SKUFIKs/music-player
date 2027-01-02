package app.music.data.local

import app.music.data.FakeProxyConfigProvider
import app.music.data.InMemoryKeyValueStorage
import app.music.domain.AuthTokens
import app.music.domain.AppLanguage
import app.music.domain.AppThemeMode
import app.music.domain.ProxyConfig
import app.music.domain.ProxyType
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class SettingsSessionStoreTest {

    @Test
    fun serverUrlDefaultsAndNormalizesTrailingSlashes() {
        val storage = InMemoryKeyValueStorage()
        val store = SettingsSessionStore(storage)

        assertEquals("http://10.0.2.2:18080", store.serverUrl())
        assertEquals(
            "http://10.0.2.2:18080",
            SettingsSessionStore.normalizeServerUrl("  "),
        )

        store.setServerUrl("  http://192.168.1.10:18080///  ")
        assertEquals("http://192.168.1.10:18080", store.serverUrl())
        assertEquals(
            "http://192.168.1.10:18080",
            SettingsSessionStore(storage).serverUrl(),
        )

        store.setServerUrl("https://music.example.test/")
        assertEquals("https://music.example.test", store.serverUrl())

        store.setServerUrl("")
        assertEquals(SettingsSessionStore.DEFAULT_SERVER_URL, store.serverUrl())
    }

    @Test
    fun tokensArePersistedAndCleared() {
        val storage = InMemoryKeyValueStorage()
        val store = SettingsSessionStore(storage)

        assertFalse(store.isLoggedIn())
        assertNull(store.accessToken())
        assertNull(store.refreshToken())

        store.saveTokens("access-1", "refresh-1")
        assertTrue(store.isLoggedIn())
        assertEquals("access-1", store.accessToken())
        assertEquals("refresh-1", store.refreshToken())

        val reopened = SettingsSessionStore(storage)
        assertTrue(reopened.isLoggedIn())
        assertEquals("access-1", reopened.accessToken())
        assertEquals("refresh-1", reopened.refreshToken())

        reopened.saveTokens(AuthTokens("access-2", "refresh-2"))
        assertEquals("access-2", store.accessToken())
        assertEquals("refresh-2", store.refreshToken())

        reopened.clearSession()
        assertFalse(store.isLoggedIn())
        assertNull(store.accessToken())
        assertNull(store.refreshToken())
        assertFalse(SettingsSessionStore(storage).isLoggedIn())
    }

    @Test
    fun changingServerOriginClearsTokensButSameOriginDoesNot() {
        val storage = InMemoryKeyValueStorage()
        val store = SettingsSessionStore(storage)
        store.setServerUrl("https://music.example")
        store.saveTokens("access", "refresh")

        store.setServerUrl("https://MUSIC.example/")
        assertTrue(store.isLoggedIn())
        store.setServerUrl("https://music.example/api")
        assertTrue(store.isLoggedIn())

        store.setServerUrl("https://other.example")
        assertFalse(store.isLoggedIn())
        assertNull(store.accessToken())
        assertNull(store.refreshToken())
    }

    @Test
    fun proxyConfigPersistsAllFieldsAndUpdatesProvider() {
        val storage = InMemoryKeyValueStorage()
        val provider = FakeProxyConfigProvider()
        val store = SettingsSessionStore(storage, provider)
        val config = ProxyConfig(
            type = ProxyType.SOCKS5,
            host = " 127.0.0.1 ",
            port = 1080,
            username = "user",
            password = "secret",
        )

        store.setProxyConfig(config)

        assertEquals(config.copy(host = "127.0.0.1"), store.proxyConfig())
        assertEquals(config.copy(host = "127.0.0.1"), provider.proxyConfig.value)
        assertEquals(listOf(config.copy(host = "127.0.0.1")), provider.updates)

        val reopened = SettingsSessionStore(storage)
        assertEquals(config.copy(host = "127.0.0.1"), reopened.proxyConfig())
    }

    @Test
    fun invalidProxyConfigIsRejectedWithoutChangingStorageOrProvider() {
        val storage = InMemoryKeyValueStorage()
        val provider = FakeProxyConfigProvider()
        val store = SettingsSessionStore(storage, provider)

        assertFailsWith<IllegalArgumentException> {
            store.setProxyConfig(ProxyConfig(type = ProxyType.HTTP, host = "", port = 8080))
        }
        assertFailsWith<IllegalArgumentException> {
            store.setProxyConfig(ProxyConfig(type = ProxyType.HTTP, host = "proxy.test", port = 0))
        }
        assertFailsWith<IllegalArgumentException> {
            store.setProxyConfig(ProxyConfig(type = ProxyType.SOCKS5, host = "proxy.test", port = 70000))
        }

        assertEquals(ProxyConfig(), store.proxyConfig())
        assertEquals(ProxyConfig(), provider.proxyConfig.value)
        assertTrue(provider.updates.isEmpty())
        assertTrue(storage.snapshot().isEmpty())
    }

    @Test
    fun storedProxyConfigIsAppliedToProviderOnCreation() {
        val storage = InMemoryKeyValueStorage()
        val config = ProxyConfig(
            type = ProxyType.HTTP,
            host = "proxy.test",
            port = 8080,
            username = "u",
            password = "p",
        )
        SettingsSessionStore(storage).setProxyConfig(config)

        val provider = FakeProxyConfigProvider()
        val reopened = SettingsSessionStore(storage, provider)

        assertEquals(config, reopened.proxyConfig())
        assertEquals(config, provider.proxyConfig.value)
    }

    @Test
    fun languageAndThemePersistAndInvalidValuesFallBackToDefaults() {
        val storage = InMemoryKeyValueStorage()
        val store = SettingsSessionStore(storage)

        assertEquals(AppLanguage.RUSSIAN, store.language())
        assertEquals(AppThemeMode.SYSTEM, store.themeMode())

        store.setLanguage(AppLanguage.ENGLISH)
        store.setThemeMode(AppThemeMode.DARK)

        val reopened = SettingsSessionStore(storage)
        assertEquals(AppLanguage.ENGLISH, reopened.language())
        assertEquals(AppThemeMode.DARK, reopened.themeMode())

        storage.putString("settings.language", "unsupported")
        storage.putString("settings.theme_mode", "unsupported")
        val invalid = SettingsSessionStore(storage)
        assertEquals(AppLanguage.RUSSIAN, invalid.language())
        assertEquals(AppThemeMode.SYSTEM, invalid.themeMode())
    }
}
