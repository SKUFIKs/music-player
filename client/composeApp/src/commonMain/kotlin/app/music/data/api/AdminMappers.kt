package app.music.data.api

import app.music.domain.AdminInvite
import app.music.domain.AdminInvitePage
import app.music.domain.AdminOverview
import app.music.domain.AdminPeriod
import app.music.domain.AdminSummary
import app.music.domain.DailyListeningStat
import app.music.domain.InviteStatuses
import app.music.domain.ListeningEventTypeStat
import app.music.domain.TopTrackStat

fun AdminOverviewDto.toDomain(): AdminOverview = AdminOverview(
    generatedAt = generatedAt,
    period = period.toDomain(),
    summary = summary.toDomain(),
    daily = daily.map(DailyListeningStatDto::toDomain),
    eventTypes = eventTypes.map(ListeningEventTypeStatDto::toDomain),
    topTracks = topTracks.map(TopTrackStatDto::toDomain),
)

fun AdminPeriodDto.toDomain(): AdminPeriod = AdminPeriod(
    days = days,
    from = from,
    to = to,
)

fun AdminSummaryDto.toDomain(): AdminSummary = AdminSummary(
    totalUsers = totalUsers,
    newUsers = newUsers,
    activeListeners = activeListeners,
    totalEvents = totalEvents,
    playComplete = playComplete,
    skips = skips,
    repeats = repeats,
    likes = likes,
    dislikes = dislikes,
    completionRate = completionRate,
    skipRate = skipRate,
    listeningMinutes = listeningMinutes,
    totalTracks = totalTracks,
    totalPlaylists = totalPlaylists,
)

fun DailyListeningStatDto.toDomain(): DailyListeningStat = DailyListeningStat(
    date = date,
    events = events,
    activeListeners = activeListeners,
    playComplete = playComplete,
    skips = skips,
    repeats = repeats,
    likes = likes,
    dislikes = dislikes,
    listeningMinutes = listeningMinutes,
)

fun ListeningEventTypeStatDto.toDomain(): ListeningEventTypeStat = ListeningEventTypeStat(
    eventType = eventType,
    count = count,
    share = share,
)

fun TopTrackStatDto.toDomain(): TopTrackStat = TopTrackStat(
    trackId = trackId,
    artist = artist,
    title = title,
    events = events,
    playComplete = playComplete,
    skips = skips,
    repeats = repeats,
    likes = likes,
    dislikes = dislikes,
    uniqueListeners = uniqueListeners,
    listeningMinutes = listeningMinutes,
)

fun AdminInviteDto.toDomain(): AdminInvite = AdminInvite(
    code = code,
    status = status,
    createdByUsername = createdByUsername,
    usedByUsername = usedByUsername,
    expiresAt = expiresAt,
    usedAt = usedAt,
    createdAt = createdAt,
)

fun AdminInvitePageDto.toDomain(): AdminInvitePage = AdminInvitePage(
    items = items.map(AdminInviteDto::toDomain),
    total = total,
    limit = limit,
    offset = offset,
)

fun InviteResponseDto.toAdminInvite(): AdminInvite = AdminInvite(
    code = code,
    status = InviteStatuses.ACTIVE,
    expiresAt = expiresAt,
)
