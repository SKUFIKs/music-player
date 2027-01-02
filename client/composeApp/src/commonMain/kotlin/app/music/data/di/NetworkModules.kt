package app.music.data.di

import app.music.data.api.MusicApiClient
import app.music.data.api.createMusicHttpClient
import app.music.data.local.EventQueue
import app.music.data.local.KeyValueStorage
import app.music.data.local.DownloadedTracksStore
import app.music.data.local.LikedTracksCache
import app.music.data.local.SettingsKeyValueStorage
import app.music.data.local.SettingsSessionStore
import app.music.data.local.StringCipher
import app.music.data.local.SqlDelightDownloadedTracksStore
import app.music.data.local.SqlDelightEventQueue
import app.music.data.local.SqlDelightLikedTracksCache
import app.music.data.local.SqlDelightTrackBlacklist
import app.music.data.local.TrackBlacklist
import app.music.data.repository.DefaultAuthRepository
import app.music.data.repository.DefaultAdminRepository
import app.music.data.repository.DefaultMusicRepository
import app.music.data.sync.EventSyncManager
import app.music.db.MusicDatabase
import app.music.domain.AuthRepository
import app.music.domain.AdminRepository
import app.music.domain.MusicRepository
import app.music.domain.ProxyConfigProvider
import app.music.domain.SettingsRepository
import app.music.extractor.AudioSourceProvider
import app.music.extractor.BackendAudioSourceProvider
import com.russhwolf.settings.Settings
import org.koin.dsl.module

/**
 * Platform-independent network/storage bindings. Requires a platform module to
 * provide [Settings], [MusicDatabase] and the Ktor engine.
 */
val networkCommonModule = module {
    single<KeyValueStorage> {
        SettingsKeyValueStorage(
            settings = get<Settings>(),
            cipher = getOrNull<StringCipher>(),
        )
    }

    single {
        SettingsSessionStore(
            storage = get<KeyValueStorage>(),
            proxyConfigProvider = getOrNull<ProxyConfigProvider>(),
        )
    }
    single<SettingsRepository> { get<SettingsSessionStore>() }

    single { MusicApiClient(httpClient = createMusicHttpClient(get()), sessionStore = get()) }

    single<EventQueue> { SqlDelightEventQueue(get<MusicDatabase>()) }
    single<LikedTracksCache> { SqlDelightLikedTracksCache(get<MusicDatabase>()) }
    single<DownloadedTracksStore> { SqlDelightDownloadedTracksStore(get<MusicDatabase>()) }
    single<TrackBlacklist> { SqlDelightTrackBlacklist(get<MusicDatabase>()) }

    single {
        EventSyncManager(api = get(), eventQueue = get()).also { it.start() }
    }

    single<AuthRepository> {
        DefaultAuthRepository(api = get(), sessionStore = get())
    }
    single<MusicRepository> {
        DefaultMusicRepository(
            api = get(),
            likedTracksCache = get(),
            eventQueue = get(),
            eventSyncManager = get(),
            trackBlacklist = get(),
        )
    }
    single<AdminRepository> { DefaultAdminRepository(api = get()) }

    single<AudioSourceProvider> {
        BackendAudioSourceProvider(
            musicRepository = get(),
            settingsRepository = get(),
        )
    }
}
