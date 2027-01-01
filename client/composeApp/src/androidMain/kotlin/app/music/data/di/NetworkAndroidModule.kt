package app.music.data.di

import app.cash.sqldelight.db.SqlDriver
import app.music.data.api.AuthorizedHttpClient
import app.music.data.local.AndroidKeystoreCipher
import app.music.data.local.provideHttpClientEngine
import app.music.data.local.provideMusicDatabase
import app.music.data.local.provideSettings
import app.music.data.local.provideSqlDriver
import app.music.data.local.StringCipher
import app.music.db.MusicDatabase
import com.russhwolf.settings.Settings
import io.ktor.client.engine.HttpClientEngine
import org.koin.android.ext.koin.androidContext
import org.koin.dsl.module

val networkAndroidModule = module {
    single<StringCipher> { AndroidKeystoreCipher() }
    single<Settings> { provideSettings() }
    single<SqlDriver> { provideSqlDriver(androidContext()) }
    single<MusicDatabase> { provideMusicDatabase(get()) }
    single<HttpClientEngine> { provideHttpClientEngine() }
    single {
        AuthorizedHttpClient(
            sessionStore = get(),
            apiClient = get(),
        )
    }
}
