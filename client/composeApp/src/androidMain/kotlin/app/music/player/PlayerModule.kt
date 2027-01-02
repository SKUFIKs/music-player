package app.music.player

import app.music.domain.AudioPlayerController
import org.koin.android.ext.koin.androidContext
import org.koin.dsl.module

val playerAndroidModule = module {
    single<AudioPlayerController> {
        AndroidAudioPlayerController(
            context = androidContext(),
            audioSourceProvider = get(),
            musicRepository = get(),
            trackDownloadManager = get(),
            settingsRepository = get(),
        )
    }
}
