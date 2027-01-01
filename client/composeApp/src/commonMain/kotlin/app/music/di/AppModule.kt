package app.music.di

import app.music.data.di.networkCommonModule
import org.koin.dsl.module

/**
 * Root common Koin module. Android/platform modules are added in MusicApplication.
 */
val appModule = module {
    includes(networkCommonModule)
}
