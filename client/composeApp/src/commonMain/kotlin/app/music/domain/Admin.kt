package app.music.domain

object InviteStatuses {
    const val ACTIVE = "active"
    const val USED = "used"
    const val EXPIRED = "expired"
}

data class AdminOverview(
    val generatedAt: String = "",
    val period: AdminPeriod = AdminPeriod(),
    val summary: AdminSummary = AdminSummary(),
    val daily: List<DailyListeningStat> = emptyList(),
    val eventTypes: List<ListeningEventTypeStat> = emptyList(),
    val topTracks: List<TopTrackStat> = emptyList(),
)

data class AdminPeriod(
    val days: Int = 30,
    val from: String = "",
    val to: String = "",
)

data class AdminSummary(
    val totalUsers: Int = 0,
    val newUsers: Int = 0,
    val activeListeners: Int = 0,
    val totalEvents: Int = 0,
    val playComplete: Int = 0,
    val skips: Int = 0,
    val repeats: Int = 0,
    val likes: Int = 0,
    val dislikes: Int = 0,
    val completionRate: Double = 0.0,
    val skipRate: Double = 0.0,
    val listeningMinutes: Double = 0.0,
    val totalTracks: Int = 0,
    val totalPlaylists: Int = 0,
)

data class DailyListeningStat(
    val date: String = "",
    val events: Int = 0,
    val activeListeners: Int = 0,
    val playComplete: Int = 0,
    val skips: Int = 0,
    val repeats: Int = 0,
    val likes: Int = 0,
    val dislikes: Int = 0,
    val listeningMinutes: Double = 0.0,
)

data class ListeningEventTypeStat(
    val eventType: String = "",
    val count: Int = 0,
    val share: Double = 0.0,
)

data class TopTrackStat(
    val trackId: String = "",
    val artist: String = "",
    val title: String = "",
    val events: Int = 0,
    val playComplete: Int = 0,
    val skips: Int = 0,
    val repeats: Int = 0,
    val likes: Int = 0,
    val dislikes: Int = 0,
    val uniqueListeners: Int = 0,
    val listeningMinutes: Double = 0.0,
)

data class AdminInvite(
    val code: String,
    val status: String = "",
    val createdByUsername: String = "",
    val usedByUsername: String? = null,
    val expiresAt: String,
    val usedAt: String? = null,
    val createdAt: String = "",
)

data class AdminInvitePage(
    val items: List<AdminInvite> = emptyList(),
    val total: Int = 0,
    val limit: Int = 0,
    val offset: Int = 0,
)
