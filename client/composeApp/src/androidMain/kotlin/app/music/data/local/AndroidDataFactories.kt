package app.music.data.local

import android.content.Context
import app.cash.sqldelight.db.SqlDriver
import app.cash.sqldelight.driver.android.AndroidSqliteDriver
import app.music.db.MusicDatabase
import com.russhwolf.settings.Settings
import io.ktor.client.engine.HttpClientEngine
import io.ktor.client.engine.okhttp.OkHttp

const val MUSIC_DATABASE_NAME = "music_player.db"

fun provideSettings(): Settings = Settings()

fun provideSqlDriver(
    context: Context,
    databaseName: String = MUSIC_DATABASE_NAME,
): SqlDriver = AndroidSqliteDriver(
    schema = MusicDatabase.Schema,
    context = context,
    name = databaseName,
)

fun provideMusicDatabase(driver: SqlDriver): MusicDatabase = MusicDatabase(driver)

fun provideHttpClientEngine(): HttpClientEngine = OkHttp.create()
