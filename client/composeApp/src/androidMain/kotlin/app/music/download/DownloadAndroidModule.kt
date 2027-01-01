package app.music.download

import app.music.domain.TrackDownloadManager
import org.koin.android.ext.koin.androidContext
import org.koin.dsl.module

val downloadAndroidModule = module {
    single<TrackDownloadManager> {
        AndroidTrackDownloadManager(
            context = androidContext(),
            authorizedHttpClient = get(),
            musicRepository = get(),
            settingsRepository = get(),
            downloadsStore = get(),
            storage = get(),
        )
    }
}
