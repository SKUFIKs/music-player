package app.music.data.api

import app.music.data.local.SettingsSessionStore
import java.util.Base64
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.runBlocking
import okhttp3.Authenticator
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.Interceptor
import okhttp3.OkHttpClient
import okhttp3.Response
import okhttp3.Route

/**
 * OkHttp client for media relay and cover requests. It adds the current JWT
 * only to requests whose scheme, host and port match the configured server,
 * proactively refreshes a token that is about to expire, and on HTTP 401
 * rotates the token pair once through the shared API refresher before retrying
 * the original request. Third-party URLs are fetched without credentials.
 *
 * No client-side proxy is configured: all traffic goes directly to the
 * configured backend HTTPS API (system VPN, if enabled, is transparent).
 */
class AuthorizedHttpClient(
    private val sessionStore: SettingsSessionStore,
    private val apiClient: MusicApiClient,
) {
    val client: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(60, TimeUnit.SECONDS)
        .writeTimeout(30, TimeUnit.SECONDS)
        .retryOnConnectionFailure(true)
        .addInterceptor(
            Interceptor { chain ->
                val originalRequest = chain.request()
                if (!isTrustedOrigin(originalRequest.url)) {
                    return@Interceptor chain.proceed(originalRequest)
                }
                var token = sessionStore.accessToken()
                if (!token.isNullOrBlank() && isJwtExpiringSoon(token)) {
                    val refreshed = refreshAccessToken(token)
                    token = refreshed ?: sessionStore.accessToken()
                }
                val request = if (token.isNullOrBlank()) {
                    originalRequest
                } else {
                    originalRequest.newBuilder()
                        .header("Authorization", "Bearer $token")
                        .build()
                }
                chain.proceed(request)
            },
        )
        .authenticator(
            Authenticator { _: Route?, response: Response ->
                if (!isTrustedOrigin(response.request.url)) {
                    return@Authenticator null
                }
                if (responseCount(response) >= MAX_AUTH_ATTEMPTS) {
                    return@Authenticator null
                }
                val failedToken = response.request
                    .header("Authorization")
                    ?.removePrefix("Bearer ")
                    ?.trim()
                val freshToken = refreshAccessToken(failedToken) ?: return@Authenticator null
                response.request.newBuilder()
                    .header("Authorization", "Bearer $freshToken")
                    .build()
            },
        )
        .build()

    private fun isTrustedOrigin(requestUrl: HttpUrl): Boolean {
        val serverUrl = sessionStore.serverUrl().toHttpUrlOrNull() ?: return false
        return requestUrl.scheme == serverUrl.scheme &&
            requestUrl.host == serverUrl.host &&
            requestUrl.port == serverUrl.port
    }

    private fun refreshAccessToken(failedToken: String?): String? =
        runBlocking {
            try {
                apiClient.refreshAccessToken(failedToken)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Throwable) {
                null
            }
        }

    private fun responseCount(response: Response): Int {
        var count = 1
        var prior = response.priorResponse
        while (prior != null) {
            count++
            prior = prior.priorResponse
        }
        return count
    }

    private companion object {
        const val MAX_AUTH_ATTEMPTS = 2
    }
}

/**
 * Reads the JWT `exp` claim without verifying the signature. Unsigned or
 * malformed tokens return false and fall back to the normal 401 refresh path.
 */
internal fun isJwtExpiringSoon(
    token: String,
    nowMillis: Long = System.currentTimeMillis(),
    skewMillis: Long = 30_000L,
): Boolean {
    val parts = token.split('.')
    if (parts.size < 2) return false
    val payload = try {
        val padded = parts[1] + "=".repeat((4 - parts[1].length % 4) % 4)
        String(Base64.getUrlDecoder().decode(padded), Charsets.UTF_8)
    } catch (_: Exception) {
        return false
    }
    val expSeconds = Regex("\"exp\"\\s*:\\s*(\\d+)")
        .find(payload)
        ?.groupValues
        ?.getOrNull(1)
        ?.toLongOrNull()
        ?: return false
    return expSeconds * 1_000L <= nowMillis + skewMillis
}
