package app.music

import android.app.Application
import app.music.data.api.AuthorizedHttpClient
import app.music.data.di.networkAndroidModule
import app.music.di.appModule
import app.music.download.downloadAndroidModule
import app.music.player.playerAndroidModule
import coil3.ImageLoader
import coil3.PlatformContext
import coil3.SingletonImageLoader
import coil3.network.okhttp.OkHttpNetworkFetcherFactory
import org.koin.android.ext.koin.androidContext
import org.koin.core.context.startKoin
import org.koin.core.context.GlobalContext

class MusicApplication : Application(), SingletonImageLoader.Factory {
    override fun onCreate() {
        super.onCreate()
        startKoin {
            androidContext(this@MusicApplication)
            modules(
                appModule,
                networkAndroidModule,
                downloadAndroidModule,
                playerAndroidModule,
            )
        }
    }

    override fun newImageLoader(context: PlatformContext): ImageLoader {
        val authorizedClient = GlobalContext.get().get<AuthorizedHttpClient>().client
        return ImageLoader.Builder(context)
            .components {
                add(
                    OkHttpNetworkFetcherFactory(
                        callFactory = { authorizedClient },
                    ),
                )
            }
            .build()
    }
}
