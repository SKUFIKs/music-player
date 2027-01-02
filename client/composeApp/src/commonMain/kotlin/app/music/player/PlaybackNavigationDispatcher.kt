package app.music.player

import app.music.domain.AppLanguage

data class PlaybackLikeState(
    val liked: Boolean = false,
    val enabled: Boolean = false,
    val trackId: String? = null,
    val recommendationId: String? = null,
    val disliked: Boolean = false,
    val language: AppLanguage = AppLanguage.RUSSIAN,
)

/**
 * In-process bridge from MediaSession transport controls (notification and
 * Bluetooth headsets) to the player controller and AppViewModel.
 */
internal object PlaybackNavigationDispatcher {
    @Volatile
    private var nextHandler: (() -> Unit)? = null

    @Volatile
    private var previousHandler: (() -> Unit)? = null

    @Volatile
    private var toggleLikeHandler: (() -> Boolean)? = null

    @Volatile
    private var dislikeAndSkipHandler: (() -> Boolean)? = null

    @Volatile
    private var likeStateListener: ((PlaybackLikeState) -> Unit)? = null

    private val stateLock = Any()
    private var likeState = PlaybackLikeState()

    fun register(next: () -> Unit, previous: () -> Unit) {
        nextHandler = next
        previousHandler = previous
    }

    fun unregister(next: () -> Unit, previous: () -> Unit) {
        if (nextHandler === next) nextHandler = null
        if (previousHandler === previous) previousHandler = null
    }

    fun registerToggleLike(handler: (() -> Boolean)?) {
        toggleLikeHandler = handler
    }

    fun registerDislikeAndSkip(handler: (() -> Boolean)?) {
        dislikeAndSkipHandler = handler
    }

    fun currentLikeState(): PlaybackLikeState = synchronized(stateLock) { likeState }

    fun updateLikeState(
        liked: Boolean,
        enabled: Boolean,
        trackId: String? = null,
        recommendationId: String? = null,
        disliked: Boolean = false,
        language: AppLanguage = AppLanguage.RUSSIAN,
    ) {
        val updated = PlaybackLikeState(
            liked = liked,
            enabled = enabled,
            trackId = trackId,
            recommendationId = recommendationId,
            disliked = disliked,
            language = language,
        )
        var changed = false
        val listener: ((PlaybackLikeState) -> Unit)?
        synchronized(stateLock) {
            if (likeState != updated) {
                likeState = updated
                changed = true
            }
            listener = likeStateListener
        }
        if (changed) {
            listener?.invoke(updated)
        }
    }

    fun setLikeStateListener(listener: ((PlaybackLikeState) -> Unit)?) {
        val current: PlaybackLikeState
        synchronized(stateLock) {
            likeStateListener = listener
            current = likeState
        }
        listener?.invoke(current)
    }

    fun requestNext(): Boolean {
        val handler = nextHandler ?: return false
        handler()
        return true
    }

    fun requestPrevious(): Boolean {
        val handler = previousHandler ?: return false
        handler()
        return true
    }

    fun requestToggleLike(): Boolean {
        val handler = toggleLikeHandler ?: return false
        return handler()
    }

    fun requestDislikeAndSkip(): Boolean {
        val handler = dislikeAndSkipHandler ?: return false
        return handler()
    }

    internal fun resetForTests() {
        nextHandler = null
        previousHandler = null
        toggleLikeHandler = null
        dislikeAndSkipHandler = null
        likeStateListener = null
        synchronized(stateLock) {
            likeState = PlaybackLikeState()
        }
    }
}
