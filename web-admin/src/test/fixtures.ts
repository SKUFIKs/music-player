import type {
  AdminInvite,
  AdminInvitePage,
  AdminOverview,
  AdminSummary,
  AdminUser,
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
