package app.music.domain

enum class PlaybackStatus {
    IDLE,
    LOADING,
    PLAYING,
    PAUSED,
    ENDED,
    ERROR,
}

data class PlaybackState(
    val currentTrack: Track? = null,
    val queue: List<Track> = emptyList(),
    val queueItems: List<QueueItem> = emptyList(),
    val currentIndex: Int = 0,
    val currentRecommendationId: String? = null,
    val status: PlaybackStatus = PlaybackStatus.IDLE,
    val positionMs: Long = 0,
    val durationMs: Long = 0,
    val bufferedPositionMs: Long = 0,
    val errorMessage: String? = null,
) {
    val isPlaying: Boolean
        get() = status == PlaybackStatus.PLAYING

    val hasPrevious: Boolean
        get() = currentIndex > 0

    val hasNext: Boolean
        get() = currentIndex in 0 until queue.lastIndex
}
