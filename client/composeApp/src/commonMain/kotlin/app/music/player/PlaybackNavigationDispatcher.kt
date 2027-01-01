package app.music.player

data class PlaybackLikeState(
    val liked: Boolean = false,
    val enabled: Boolean = false,
    val trackId: String? = null,
    val recommendationId: String? = null,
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

    fun currentLikeState(): PlaybackLikeState = synchronized(stateLock) { likeState }

    fun updateLikeState(
        liked: Boolean,
        enabled: Boolean,
        trackId: String? = null,
        recommendationId: String? = null,
    ) {
        val updated = PlaybackLikeState(
            liked = liked,
            enabled = enabled,
            trackId = trackId,
            recommendationId = recommendationId,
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

    internal fun resetForTests() {
        nextHandler = null
        previousHandler = null
        toggleLikeHandler = null
        likeStateListener = null
        synchronized(stateLock) {
            likeState = PlaybackLikeState()
        }
    }
}
