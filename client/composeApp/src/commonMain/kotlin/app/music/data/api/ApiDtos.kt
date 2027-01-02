package app.music.data.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
data class ErrorDetailDto(
    val code: String,
    val message: String,
)

@Serializable
data class ErrorResponseDto(
    val error: ErrorDetailDto,
)

@Serializable
data class HealthResponseDto(
    val status: String,
)

@Serializable
data class RegisterRequestDto(
    val username: String,
    val password: String,
    @SerialName("invite_code") val inviteCode: String,
    @SerialName("device_name") val deviceName: String,
)

@Serializable
data class LoginRequestDto(
    val username: String,
    val password: String,
    @SerialName("device_name") val deviceName: String,
)

@Serializable
data class RefreshRequestDto(
    @SerialName("refresh_token") val refreshToken: String,
)

@Serializable
data class CreateInviteRequestDto(
    @SerialName("expires_in_hours") val expiresInHours: Long,
)

@Serializable
data class InviteResponseDto(
    val code: String,
    @SerialName("expires_at") val expiresAt: String,
)

@Serializable
data class UserDto(
    val id: String,
    val username: String,
    val role: String,
)

@Serializable
data class UserProfileDto(
    val id: String,
    val username: String,
    val role: String,
    @SerialName("created_at") val createdAt: String = "",
)

@Serializable
data class AuthSessionDto(
    val user: UserDto,
    @SerialName("access_token") val accessToken: String,
    @SerialName("refresh_token") val refreshToken: String,
)

@Serializable
data class TokenPairDto(
    @SerialName("access_token") val accessToken: String,
    @SerialName("refresh_token") val refreshToken: String,
)

@Serializable
data class TrackSourceDto(
    val provider: String,
    @SerialName("external_id") val externalId: String,
)

@Serializable
data class TrackResolveRequestDto(
    val provider: String,
    @SerialName("external_id") val externalId: String,
    val artist: String,
    val title: String,
    val album: String = "",
    @SerialName("duration_sec") val durationSec: Int,
    @SerialName("cover_url") val coverUrl: String = "",
)

@Serializable
data class TrackResolveResponseDto(
    @SerialName("track_id") val trackId: String,
    val created: Boolean,
)

@Serializable
data class SearchTrackDto(
    @SerialName("video_id") val videoId: String,
    val title: String,
    val artist: String,
    @SerialName("duration_sec") val durationSec: Int = 0,
    @SerialName("cover_url") val coverUrl: String = "",
)

@Serializable
data class SearchResponseDto(
    val items: List<SearchTrackDto> = emptyList(),
)

@Serializable
data class ReactionRequestDto(
    val reaction: Int,
    @SerialName("recommendation_id") val recommendationId: String? = null,
)

@Serializable
data class ListeningEventDto(
    @SerialName("track_id") val trackId: String,
    @SerialName("event_type") val eventType: String,
    @SerialName("listen_percent") val listenPercent: Int,
    @SerialName("occurred_at") val occurredAt: String,
    @SerialName("recommendation_id") val recommendationId: String? = null,
)

@Serializable
data class EventsRequestDto(
    val events: List<ListeningEventDto>,
)

@Serializable
data class EventsIngestedResponseDto(
    val ingested: Int,
)

@Serializable
data class LikedTrackDto(
    @SerialName("track_id") val trackId: String,
    val artist: String,
    val title: String,
    val album: String = "",
    @SerialName("duration_sec") val durationSec: Int = 0,
    @SerialName("cover_url") val coverUrl: String = "",
    @SerialName("liked_at") val likedAt: String = "",
    val sources: List<TrackSourceDto> = emptyList(),
)

@Serializable
data class LibraryLikesResponseDto(
    val items: List<LikedTrackDto> = emptyList(),
    val total: Int = 0,
    val limit: Int = 50,
    val offset: Int = 0,
)

@Serializable
data class RecommendationWaveResponseDto(
    @SerialName("batch_id") val batchId: String,
    @SerialName("cold_start") val coldStart: Boolean = false,
    val items: List<RecommendationItemDto> = emptyList(),
    @SerialName("session_id") val sessionId: String? = null,
)

@Serializable
data class RecommendationItemDto(
    @SerialName("recommendation_id") val recommendationId: String,
    @SerialName("track_id") val trackId: String? = null,
    val artist: String,
    val title: String,
    @SerialName("duration_sec") val durationSec: Int = 0,
    @SerialName("cover_url") val coverUrl: String = "",
    @SerialName("source_bucket") val sourceBucket: String,
    @SerialName("graph_provider") val graphProvider: String,
    val sources: List<TrackSourceDto> = emptyList(),
)

@Serializable
data class RelatedTrackInputDto(
    @SerialName("external_id") val externalId: String,
    val artist: String,
    val title: String,
    @SerialName("duration_sec") val durationSec: Int,
    @SerialName("cover_url") val coverUrl: String = "",
)

@Serializable
data class RelatedTracksRequestDto(
    val provider: String,
    val items: List<RelatedTrackInputDto>,
)

@Serializable
data class RelatedTracksIngestedResponseDto(
    val ingested: Int,
)

@Serializable
data class PlaylistDto(
    val id: String,
    @SerialName("owner_id") val ownerId: String = "",
    @SerialName("owner_username") val ownerUsername: String = "",
    val title: String,
    @SerialName("is_collaborative") val isCollaborative: Boolean = false,
    @SerialName("track_count") val trackCount: Int = 0,
    @SerialName("created_at") val createdAt: String = "",
    @SerialName("updated_at") val updatedAt: String = "",
)

@Serializable
data class PlaylistListResponseDto(
    val items: List<PlaylistDto> = emptyList(),
)

@Serializable
data class PlaylistDetailDto(
    val id: String,
    @SerialName("owner_id") val ownerId: String = "",
    @SerialName("owner_username") val ownerUsername: String = "",
    val title: String,
    @SerialName("is_collaborative") val isCollaborative: Boolean = false,
    @SerialName("track_count") val trackCount: Int = 0,
    @SerialName("created_at") val createdAt: String = "",
    @SerialName("updated_at") val updatedAt: String = "",
    val tracks: List<PlaylistTrackDto> = emptyList(),
)

@Serializable
data class PlaylistTrackDto(
    @SerialName("track_id") val trackId: String,
    val artist: String,
    val title: String,
    val album: String = "",
    @SerialName("duration_sec") val durationSec: Int = 0,
    @SerialName("cover_url") val coverUrl: String = "",
    val position: Int,
    @SerialName("added_by") val addedBy: String? = null,
    @SerialName("added_at") val addedAt: String = "",
    val sources: List<TrackSourceDto> = emptyList(),
)

@Serializable
data class CreatePlaylistRequestDto(
    val title: String,
    @SerialName("is_collaborative") val isCollaborative: Boolean,
)

@Serializable
data class UpdatePlaylistRequestDto(
    val title: String? = null,
    @SerialName("is_collaborative") val isCollaborative: Boolean? = null,
)

@Serializable
data class AddPlaylistTrackRequestDto(
    @SerialName("track_id") val trackId: String,
)

@Serializable
data class PlaylistTrackAddedDto(
    @SerialName("track_id") val trackId: String,
    val position: Int,
)

@Serializable
data class TrackLyricsResponseDto(
    @SerialName("track_id") val trackId: String,
    @SerialName("synced_lyrics") val syncedLyrics: String = "",
    @SerialName("plain_lyrics") val plainLyrics: String = "",
    val instrumental: Boolean = false,
)

@Serializable
data class AdminOverviewDto(
    @SerialName("generated_at") val generatedAt: String = "",
    val period: AdminPeriodDto = AdminPeriodDto(),
    val summary: AdminSummaryDto = AdminSummaryDto(),
    val daily: List<DailyListeningStatDto> = emptyList(),
    @SerialName("event_types") val eventTypes: List<ListeningEventTypeStatDto> = emptyList(),
    @SerialName("top_tracks") val topTracks: List<TopTrackStatDto> = emptyList(),
)

@Serializable
data class AdminPeriodDto(
    val days: Int = 30,
    val from: String = "",
    val to: String = "",
)

@Serializable
data class AdminSummaryDto(
    @SerialName("total_users") val totalUsers: Int = 0,
    @SerialName("new_users") val newUsers: Int = 0,
    @SerialName("active_listeners") val activeListeners: Int = 0,
    @SerialName("total_events") val totalEvents: Int = 0,
    @SerialName("play_complete") val playComplete: Int = 0,
    val skips: Int = 0,
    val repeats: Int = 0,
    val likes: Int = 0,
    val dislikes: Int = 0,
    @SerialName("completion_rate") val completionRate: Double = 0.0,
    @SerialName("skip_rate") val skipRate: Double = 0.0,
    @SerialName("listening_minutes") val listeningMinutes: Double = 0.0,
    @SerialName("total_tracks") val totalTracks: Int = 0,
    @SerialName("total_playlists") val totalPlaylists: Int = 0,
)

@Serializable
data class DailyListeningStatDto(
    val date: String = "",
    val events: Int = 0,
    @SerialName("active_listeners") val activeListeners: Int = 0,
    @SerialName("play_complete") val playComplete: Int = 0,
    val skips: Int = 0,
    val repeats: Int = 0,
    val likes: Int = 0,
    val dislikes: Int = 0,
    @SerialName("listening_minutes") val listeningMinutes: Double = 0.0,
)

@Serializable
data class ListeningEventTypeStatDto(
    @SerialName("event_type") val eventType: String = "",
    val count: Int = 0,
    val share: Double = 0.0,
)

@Serializable
data class TopTrackStatDto(
    @SerialName("track_id") val trackId: String = "",
    val artist: String = "",
    val title: String = "",
    val events: Int = 0,
    @SerialName("play_complete") val playComplete: Int = 0,
    val skips: Int = 0,
    val repeats: Int = 0,
    val likes: Int = 0,
    val dislikes: Int = 0,
    @SerialName("unique_listeners") val uniqueListeners: Int = 0,
    @SerialName("listening_minutes") val listeningMinutes: Double = 0.0,
)

@Serializable
data class AdminInviteDto(
    val code: String = "",
    val status: String = "",
    @SerialName("created_by_username") val createdByUsername: String = "",
    @SerialName("used_by_username") val usedByUsername: String? = null,
    @SerialName("expires_at") val expiresAt: String = "",
    @SerialName("used_at") val usedAt: String? = null,
    @SerialName("created_at") val createdAt: String = "",
)

@Serializable
data class AdminInvitePageDto(
    val items: List<AdminInviteDto> = emptyList(),
    val total: Int = 0,
    val limit: Int = 0,
    val offset: Int = 0,
)
