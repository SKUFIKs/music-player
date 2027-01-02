import type {
  AdminInvite,
  AdminInvitePage,
  AdminListeningEvent,
  AdminListeningEventPage,
  AdminOverview,
  AdminSummary,
  AdminUser,
  RecommendationSettings,
  RecommendationStats,
  StoredSession,
} from '../api/types'

export const adminUser: AdminUser = {
  id: '11111111-1111-7111-8111-111111111111',
  username: 'root',
  role: 'admin',
}

export const adminSession: StoredSession = {
  accessToken: 'access-1',
  refreshToken: 'refresh-1',
  user: adminUser,
}

export function makeOverview(
  days = 30,
  summaryOverrides: Partial<AdminSummary> = {},
): AdminOverview {
  return {
    generatedAt: '2027-01-01T12:30:00Z',
    period: {
      days,
      from: '2026-12-30T00:00:00Z',
      to: '2027-01-01T12:30:00Z',
    },
    summary: {
      totalUsers: 10,
      newUsers: 3,
      activeListeners: 4,
      totalEvents: 20,
      playComplete: 9,
      skips: 6,
      repeats: 2,
      likes: 2,
      dislikes: 1,
      completionRate: 0.6,
      skipRate: 0.4,
      listeningMinutes: 42.5,
      totalTracks: 100,
      totalPlaylists: 8,
      ...summaryOverrides,
    },
    daily: [
      {
        date: '2026-12-30',
        events: 4,
        activeListeners: 2,
        playComplete: 2,
        skips: 1,
        repeats: 0,
        likes: 1,
        dislikes: 0,
        listeningMinutes: 8,
      },
      {
        date: '2026-12-31',
        events: 10,
        activeListeners: 3,
        playComplete: 5,
        skips: 3,
        repeats: 1,
        likes: 1,
        dislikes: 0,
        listeningMinutes: 20.5,
      },
      {
        date: '2027-01-01',
        events: 6,
        activeListeners: 4,
        playComplete: 2,
        skips: 2,
        repeats: 1,
        likes: 0,
        dislikes: 1,
        listeningMinutes: 14,
      },
    ],
    hourly: Array.from({ length: 24 }, (_, hour) => {
      const events = hour >= 8 && hour <= 20 ? Math.max(1, 4 - Math.abs(12 - hour)) : 0
      return {
        hour,
        events,
        activeListeners: events > 0 ? Math.min(events, 4) : 0,
        listeningMinutes: events * 2,
      }
    }),
    eventTypes: [
      { eventType: 'play_complete', count: 9, share: 0.45 },
      { eventType: 'skip', count: 6, share: 0.3 },
      { eventType: 'repeat', count: 2, share: 0.1 },
      { eventType: 'like', count: 2, share: 0.1 },
      { eventType: 'dislike', count: 1, share: 0.05 },
    ],
    topTracks: [
      {
        trackId: '33333333-3333-7333-8333-333333333333',
        artist: 'Artist One',
        title: 'Track 1',
        events: 12,
        playComplete: 5,
        skips: 3,
        repeats: 2,
        likes: 1,
        dislikes: 1,
        uniqueListeners: 3,
        listeningMinutes: 12.25,
      },
      {
        trackId: '44444444-4444-7444-8444-444444444444',
        artist: 'Artist Two',
        title: 'Track 2',
        events: 8,
        playComplete: 4,
        skips: 3,
        repeats: 0,
        likes: 1,
        dislikes: 0,
        uniqueListeners: 2,
        listeningMinutes: 9,
      },
    ],
    topArtists: [
      {
        artist: 'Artist One',
        events: 12,
        playComplete: 5,
        skips: 3,
        uniqueListeners: 3,
        listeningMinutes: 12.25,
      },
      {
        artist: 'Artist Two',
        events: 8,
        playComplete: 4,
        skips: 3,
        uniqueListeners: 2,
        listeningMinutes: 9,
      },
    ],
  }
}

export function makeInvite(
  code: string,
  status: 'active' | 'used' | 'expired' = 'active',
): AdminInvite {
  return {
    code,
    status,
    createdByUsername: 'root',
    usedByUsername: status === 'used' ? 'alice' : null,
    expiresAt: '2027-01-08T12:00:00Z',
    usedAt: status === 'used' ? '2027-01-02T09:15:00Z' : null,
    createdAt: '2027-01-01T12:00:00Z',
  }
}

export function makeInvitePage(
  items: AdminInvite[],
  total: number,
  limit = 20,
  offset = 0,
): AdminInvitePage {
  return { items, total, limit, offset }
}

export function makeListeningEvent(
  id: number,
  overrides: Partial<AdminListeningEvent> = {},
): AdminListeningEvent {
  return {
    id,
    createdAt: '2027-01-01T12:30:00Z',
    userId: '22222222-2222-7222-8222-222222222222',
    username: 'alice',
    trackId: '33333333-3333-7333-8333-333333333333',
    artist: 'Artist One',
    title: 'Track 1',
    eventType: 'play_complete',
    listenPercent: 100,
    recommendationId: '55555555-5555-7555-8555-555555555555',
    ...overrides,
  }
}

export function makeListeningEventPage(
  items: AdminListeningEvent[],
  total: number,
  limit = 25,
  offset = 0,
): AdminListeningEventPage {
  return { items, total, limit, offset }
}

export function makeRecommendationStats(
  days = 30,
  overrides: Partial<RecommendationStats> = {},
): RecommendationStats {
  return {
    generatedAt: '2027-01-01T12:30:00Z',
    period: {
      days,
      from: '2026-12-02T00:00:00Z',
      to: '2027-01-01T12:30:00Z',
    },
    days,
    summary: {
      impressions: 120,
      uniqueUsers: 8,
      uniqueTracks: 20,
      playComplete: 50,
      skips: 30,
      likes: 12,
      dislikes: 3,
      completionRate: 0.4167,
      skipRate: 0.25,
      likeRate: 0.1,
    },
    daily: [
      {
        date: '2026-12-31',
        impressions: 45,
        playComplete: 19,
        skips: 10,
        likes: 5,
        dislikes: 1,
      },
      {
        date: '2027-01-01',
        impressions: 75,
        playComplete: 31,
        skips: 20,
        likes: 7,
        dislikes: 2,
      },
    ],
    groups: [
      {
        sourceBucket: 'graph_discovery',
        graphProvider: 'yt_related',
        impressions: 80,
        playComplete: 36,
        skips: 18,
        likes: 9,
        dislikes: 2,
        completionRate: 0.45,
        skipRate: 0.225,
        likeRate: 0.1125,
      },
      {
        sourceBucket: 'familiar',
        graphProvider: 'none',
        impressions: 40,
        playComplete: 14,
        skips: 12,
        likes: 3,
        dislikes: 1,
        completionRate: 0.35,
        skipRate: 0.3,
        likeRate: 0.075,
      },
    ],
    topTracks: [
      {
        trackId: '33333333-3333-7333-8333-333333333333',
        artist: 'Recommended Artist',
        title: 'Recommended Track',
        impressions: 60,
        playComplete: 30,
        skips: 12,
        likes: 8,
        dislikes: 1,
        completionRate: 0.5,
        skipRate: 0.2,
        likeRate: 0.1333,
        averageRank: 1.4,
      },
      {
        trackId: null,
        artist: 'Artist Two',
        title: 'Recommended Track 2',
        impressions: 35,
        playComplete: 12,
        skips: 10,
        likes: 2,
        dislikes: 1,
        completionRate: 0.3429,
        skipRate: 0.2857,
        likeRate: 0.0571,
        averageRank: 3.2,
      },
    ],
    ...overrides,
  }
}

export function makeRecommendationSettings(
  overrides: Partial<RecommendationSettings> = {},
): RecommendationSettings {
  return {
    graphDiscoveryWeight: 4,
    familiarWeight: 3,
    socialWeight: 2,
    explorationWeight: 1,
    decayLambda: 0.03,
    profileHorizonDays: 90,
    recentPlayedHours: 48,
    familiarUnplayedHours: 168,
    skipWindowMinutes: 15,
    skipPenaltyMultiplier: 0.2,
    coldStartMinPositive: 3,
    antiClumpWindow: 4,
    updatedAt: '2027-01-01T12:30:00Z',
    updatedByUsername: 'root',
    ...overrides,
  }
}

export function overviewDto(days = 7) {
  return {
    generated_at: '2027-01-01T12:30:00Z',
    period: {
      days,
      from: '2026-12-26T00:00:00Z',
      to: '2027-01-01T12:30:00Z',
    },
    summary: {
      total_users: 10,
      new_users: 3,
      active_listeners: 4,
      total_events: 20,
      play_complete: 9,
      skips: 6,
      repeats: 2,
      likes: 2,
      dislikes: 1,
      completion_rate: 0.6,
      skip_rate: 0.4,
      listening_minutes: 42.5,
      total_tracks: 100,
      total_playlists: 8,
    },
    daily: [
      {
        date: '2027-01-01',
        events: 20,
        active_listeners: 4,
        play_complete: 9,
        skips: 6,
        repeats: 2,
        likes: 2,
        dislikes: 1,
        listening_minutes: 42.5,
      },
    ],
    hourly: [
      {
        hour: 9,
        events: 4,
        active_listeners: 2,
        listening_minutes: 8,
      },
      {
        hour: 18,
        events: 6,
        active_listeners: 3,
        listening_minutes: 12.5,
      },
    ],
    event_types: [
      { event_type: 'play_complete', count: 9, share: 0.45 },
      { event_type: 'skip', count: 6, share: 0.3 },
      { event_type: 'repeat', count: 2, share: 0.1 },
      { event_type: 'like', count: 2, share: 0.1 },
      { event_type: 'dislike', count: 1, share: 0.05 },
    ],
    top_tracks: [
      {
        track_id: '33333333-3333-7333-8333-333333333333',
        artist: 'Artist One',
        title: 'Track 1',
        events: 12,
        play_complete: 5,
        skips: 3,
        repeats: 2,
        likes: 1,
        dislikes: 1,
        unique_listeners: 3,
        listening_minutes: 12.25,
      },
    ],
    top_artists: [
      {
        artist: 'Artist One',
        events: 12,
        play_complete: 5,
        skips: 3,
        unique_listeners: 3,
        listening_minutes: 12.25,
      },
    ],
  }
}

export function invitePageDto() {
  return {
    items: [
      {
        code: 'INV-ACTIVE',
        status: 'active',
        created_by_username: 'root',
        used_by_username: null,
        expires_at: '2027-01-08T12:00:00Z',
        used_at: null,
        created_at: '2027-01-01T12:00:00Z',
      },
      {
        code: 'INV-USED',
        status: 'used',
        created_by_username: 'root',
        used_by_username: 'alice',
        expires_at: '2027-01-08T12:00:00Z',
        used_at: '2027-01-02T09:15:00Z',
        created_at: '2027-01-01T11:00:00Z',
      },
    ],
    total: 3,
    limit: 20,
    offset: 0,
  }
}

export function listeningEventPageDto() {
  return {
    items: [
      {
        id: 101,
        created_at: '2027-01-01T12:30:00Z',
        user_id: '22222222-2222-7222-8222-222222222222',
        username: 'alice',
        track_id: '33333333-3333-7333-8333-333333333333',
        artist: 'Artist One',
        title: 'Track 1',
        event_type: 'play_complete',
        listen_percent: 100,
        recommendation_id: '55555555-5555-7555-8555-555555555555',
      },
      {
        id: 102,
        created_at: '2027-01-01T12:25:00Z',
        user_id: '44444444-4444-7444-8444-444444444444',
        username: 'bob',
        track_id: '66666666-6666-7666-8666-666666666666',
        artist: 'Artist Two',
        title: 'Track 2',
        event_type: 'skip',
        listen_percent: 15,
        recommendation_id: null,
      },
    ],
    total: 3,
    limit: 25,
    offset: 0,
  }
}

export function recommendationStatsDto(days = 7) {
  return {
    generated_at: '2027-01-01T12:30:00Z',
    period: {
      days,
      from: '2026-12-25T00:00:00Z',
      to: '2027-01-01T12:30:00Z',
    },
    days,
    summary: {
      impressions: 120,
      unique_users: 8,
      unique_tracks: 20,
      play_complete: 50,
      skips: 30,
      likes: 12,
      dislikes: 3,
      completion_rate: 0.4167,
      skip_rate: 0.25,
      like_rate: 0.1,
    },
    daily: [
      {
        date: '2026-12-31',
        impressions: 45,
        play_complete: 19,
        skips: 10,
        likes: 5,
        dislikes: 1,
      },
      {
        date: '2027-01-01',
        impressions: 75,
        play_complete: 31,
        skips: 20,
        likes: 7,
        dislikes: 2,
      },
    ],
    groups: [
      {
        source_bucket: 'graph_discovery',
        graph_provider: 'yt_related',
        impressions: 80,
        play_complete: 36,
        skips: 18,
        likes: 9,
        dislikes: 2,
        completion_rate: 0.45,
        skip_rate: 0.225,
        like_rate: 0.1125,
      },
      {
        source_bucket: 'familiar',
        graph_provider: 'none',
        impressions: 40,
        play_complete: 14,
        skips: 12,
        likes: 3,
        dislikes: 1,
        completion_rate: 0.35,
        skip_rate: 0.3,
        like_rate: 0.075,
      },
    ],
    top_tracks: [
      {
        track_id: '33333333-3333-7333-8333-333333333333',
        artist: 'Recommended Artist',
        title: 'Recommended Track',
        impressions: 60,
        play_complete: 30,
        skips: 12,
        likes: 8,
        dislikes: 1,
        completion_rate: 0.5,
        skip_rate: 0.2,
        like_rate: 0.1333,
        average_rank: 1.4,
      },
      {
        track_id: null,
        artist: 'Artist Two',
        title: 'Recommended Track 2',
        impressions: 35,
        play_complete: 12,
        skips: 10,
        likes: 2,
        dislikes: 1,
        completion_rate: 0.3429,
        skip_rate: 0.2857,
        like_rate: 0.0571,
        average_rank: 3.2,
      },
    ],
  }
}

export function recommendationSettingsDto() {
  return {
    settings: {
      graph_discovery_weight: 4,
      familiar_weight: 3,
      social_weight: 2,
      exploration_weight: 1,
      decay_lambda: 0.03,
      profile_horizon_days: 90,
      recent_played_hours: 48,
      familiar_unplayed_hours: 168,
      skip_window_minutes: 15,
      skip_penalty_multiplier: 0.2,
      cold_start_min_positive: 3,
      anti_clump_window: 4,
      updated_at: '2027-01-01T12:30:00Z',
      updated_by_username: 'root',
    },
  }
}
