package app.music.data.repository

import app.music.data.api.MusicApiClient
import app.music.data.api.toDomain
import app.music.data.local.SettingsSessionStore
import app.music.domain.AuthenticationExpiredException
import app.music.domain.AuthRepository
import app.music.domain.User
import kotlinx.coroutines.CancellationException

class DefaultAuthRepository(
    private val api: MusicApiClient,
    private val sessionStore: SettingsSessionStore,
) : AuthRepository {

    override fun isLoggedIn(): Boolean = sessionStore.isLoggedIn()

    override suspend fun register(
        username: String,
        password: String,
        inviteCode: String,
        deviceName: String,
    ): User {
        val session = api.register(
            username = username,
            password = password,
            inviteCode = inviteCode,
            deviceName = deviceName,
        )
        sessionStore.saveTokens(session.accessToken, session.refreshToken)
        return session.user.toDomain().also(sessionStore::saveUser)
    }

    override suspend fun login(
        username: String,
        password: String,
        deviceName: String,
    ): User {
        val session = api.login(
            username = username,
            password = password,
            deviceName = deviceName,
        )
        sessionStore.saveTokens(session.accessToken, session.refreshToken)
        return session.user.toDomain().also(sessionStore::saveUser)
    }

    override suspend fun currentUser(): User {
        return try {
            api.me().toDomain().also(sessionStore::saveUser)
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (error: AuthenticationExpiredException) {
            throw error
        } catch (error: Throwable) {
            sessionStore.cachedUser() ?: throw error
        }
    }

    override suspend fun refreshSession(): Boolean {
        val refreshToken = sessionStore.refreshToken()
        if (refreshToken.isNullOrBlank()) {
            sessionStore.clearSession()
            return false
        }
        return api.forceRefreshAccessToken()
    }

    override fun logout() {
        sessionStore.clearSession()
    }
}
