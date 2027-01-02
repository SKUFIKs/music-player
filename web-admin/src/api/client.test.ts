import { describe, expect, it, vi } from 'vitest'
import {
  ApiError,
  ApiClient,
  BrowserSessionStore,
  isAbortError,
  type SessionStore,
} from './client'
import type { StoredSession } from './types'
import {
  adminSession,
  invitePageDto,
  listeningEventPageDto,
  overviewDto,
  recommendationSettingsDto,
  recommendationStatsDto,
} from '../test/fixtures'

type FetchFn = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>

class MemorySessionStore implements SessionStore {
  saved: StoredSession | null = null
  saveCalls = 0
  clearCalls = 0

  load(): StoredSession | null {
    return this.saved
  }

  save(session: StoredSession): void {
    this.saved = session
    this.saveCalls += 1
  }

  clear(): void {
    this.saved = null
    this.clearCalls += 1
  }
}

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function errorResponse(status: number, code: string, message: string): Response {
  return jsonResponse({ error: { code, message } }, status)
}

function authHeader(init?: RequestInit): string | null {
  return new Headers(init?.headers).get('Authorization')
}

function createClient(fetchMock: ReturnType<typeof vi.fn<FetchFn>>, store = new MemorySessionStore()) {
  const client = new ApiClient({
    baseUrl: 'http://api.test/',
    fetchImpl: fetchMock,
    store,
  })
  return { client, store }
}

describe('ApiClient', () => {
  it('logs in an admin, saves the session and sends the device name', async () => {
    const fetchMock = vi.fn<FetchFn>().mockResolvedValueOnce(
      jsonResponse({
        user: { id: 'a1', username: 'root', role: 'admin' },
        access_token: 'access-1',
        refresh_token: 'refresh-1',
      }),
    )
    const { client, store } = createClient(fetchMock)

    const session = await client.login('root', 'secret')

    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [url, init] = fetchMock.mock.calls[0]!
    expect(url).toBe('http://api.test/api/v1/auth/login')
    expect(init?.method).toBe('POST')
    expect(authHeader(init)).toBeNull()
    expect(JSON.parse(String(init?.body))).toEqual({
      username: 'root',
      password: 'secret',
      device_name: 'Web Admin',
    })
    expect(session.user.role).toBe('admin')
    expect(store.saved).toEqual(session)
  })

  it('rejects a non-admin login without storing tokens', async () => {
    const fetchMock = vi.fn<FetchFn>().mockResolvedValueOnce(
      jsonResponse({
        user: { id: 'u1', username: 'alice', role: 'user' },
        access_token: 'access-1',
        refresh_token: 'refresh-1',
      }),
    )
    const { client, store } = createClient(fetchMock)

    const error = await client.login('alice', 'secret').catch((caught: unknown) => caught)

    expect(error).toBeInstanceOf(ApiError)
    expect((error as ApiError).status).toBe(403)
    expect((error as ApiError).code).toBe('ADMIN_REQUIRED')
    expect(store.saved).toBeNull()
  })

  it('loads overview with bearer auth and maps snake_case fields', async () => {
    const fetchMock = vi.fn<FetchFn>().mockResolvedValueOnce(jsonResponse(overviewDto(7)))
    const store = new MemorySessionStore()
    store.saved = adminSession
    const { client } = createClient(fetchMock, store)
    client.restoreSession()

    const overview = await client.getOverview(7)

    const [url, init] = fetchMock.mock.calls[0]!
    expect(url).toBe('http://api.test/api/v1/admin/overview?days=7')
    expect(authHeader(init)).toBe('Bearer access-1')
    expect(overview.period.days).toBe(7)
    expect(overview.summary.activeListeners).toBe(4)
    expect(overview.summary.completionRate).toBe(0.6)
    expect(overview.eventTypes[0]).toEqual({
      eventType: 'play_complete',
      count: 9,
      share: 0.45,
    })
    expect(overview.topTracks[0].trackId).toBe('33333333-3333-7333-8333-333333333333')
    expect(overview.topTracks[0].uniqueListeners).toBe(3)
    expect(overview.daily[0].activeListeners).toBe(4)
    expect(overview.hourly[0]).toEqual({
      hour: 9,
      events: 4,
      activeListeners: 2,
      listeningMinutes: 8,
    })
    expect(overview.topArtists[0]).toEqual({
      artist: 'Artist One',
      events: 12,
      playComplete: 5,
      skips: 3,
      uniqueListeners: 3,
      listeningMinutes: 12.25,
    })
  })

  it('loads listening events with optional filters, maps fields and omits empty filters', async () => {
    const fetchMock = vi
      .fn<FetchFn>()
      .mockResolvedValueOnce(jsonResponse(listeningEventPageDto()))
      .mockResolvedValueOnce(
        jsonResponse({ items: [], total: 0, limit: 25, offset: 25 }),
      )
    const store = new MemorySessionStore()
    store.saved = adminSession
    const { client } = createClient(fetchMock, store)
    client.restoreSession()

    const page = await client.getListeningEvents(7, 25, 0, ' skip ', ' alice ')

    const [url, init] = fetchMock.mock.calls[0]!
    expect(url).toBe(
      'http://api.test/api/v1/admin/listening/events?days=7&limit=25&offset=0&event_type=skip&search=alice',
    )
    expect(authHeader(init)).toBe('Bearer access-1')
    expect(page).toMatchObject({ total: 3, limit: 25, offset: 0 })
    expect(page.items[0]).toEqual({
      id: 101,
      createdAt: '2027-01-01T12:30:00Z',
      userId: '22222222-2222-7222-8222-222222222222',
      username: 'alice',
      trackId: '33333333-3333-7333-8333-333333333333',
      artist: 'Artist One',
      title: 'Track 1',
      eventType: 'play_complete',
      listenPercent: 100,
      recommendationId: '55555555-5555-7555-8555-555555555555',
    })
    expect(page.items[1].recommendationId).toBeNull()

    await client.getListeningEvents(30, 25, 25, '   ', '')
    const [plainUrl] = fetchMock.mock.calls[1]!
    expect(plainUrl).toBe(
      'http://api.test/api/v1/admin/listening/events?days=30&limit=25&offset=25',
    )
  })

  it('loads recommendation stats and maps nested snake_case fields', async () => {
    const fetchMock = vi
      .fn<FetchFn>()
      .mockResolvedValueOnce(jsonResponse(recommendationStatsDto(7)))
    const store = new MemorySessionStore()
    store.saved = adminSession
    const { client } = createClient(fetchMock, store)
    client.restoreSession()

    const stats = await client.getRecommendationStats(7)

    const [url, init] = fetchMock.mock.calls[0]!
    expect(url).toBe('http://api.test/api/v1/admin/recommendations/stats?days=7')
    expect(authHeader(init)).toBe('Bearer access-1')
    expect(stats.generatedAt).toBe('2027-01-01T12:30:00Z')
    expect(stats.period.days).toBe(7)
    expect(stats.days).toBe(7)
    expect(stats.summary).toEqual({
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
    })
    expect(stats.daily[0]).toEqual({
      date: '2026-12-31',
      impressions: 45,
      playComplete: 19,
      skips: 10,
      likes: 5,
      dislikes: 1,
    })
    expect(stats.groups[0]).toEqual({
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
    })
    expect(stats.topTracks[0]).toMatchObject({
      trackId: '33333333-3333-7333-8333-333333333333',
      title: 'Recommended Track',
      averageRank: 1.4,
      likeRate: 0.1333,
    })
    expect(stats.topTracks[1].trackId).toBeNull()
  })

  it('loads settings and updates them with a snake_case numeric-only PUT body', async () => {
    const updatedDto = recommendationSettingsDto()
    updatedDto.settings.graph_discovery_weight = 9
    updatedDto.settings.updated_at = '2027-01-02T09:00:00Z'
    updatedDto.settings.updated_by_username = 'admin2'
    const fetchMock = vi
      .fn<FetchFn>()
      .mockResolvedValueOnce(jsonResponse(recommendationSettingsDto()))
      .mockResolvedValueOnce(jsonResponse(updatedDto))
    const store = new MemorySessionStore()
    store.saved = adminSession
    const { client } = createClient(fetchMock, store)
    client.restoreSession()

    const settings = await client.getRecommendationSettings()
    expect(settings).toMatchObject({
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
    })
    const [getUrl, getInit] = fetchMock.mock.calls[0]!
    expect(getUrl).toBe('http://api.test/api/v1/admin/recommendations/settings')
    expect(authHeader(getInit)).toBe('Bearer access-1')

    const input = {
      graphDiscoveryWeight: 9,
      familiarWeight: 3,
      socialWeight: 2,
      explorationWeight: 1,
      decayLambda: 0.05,
      profileHorizonDays: 90,
      recentPlayedHours: 48,
      familiarUnplayedHours: 168,
      skipWindowMinutes: 15,
      skipPenaltyMultiplier: 0.25,
      coldStartMinPositive: 3,
      antiClumpWindow: 4,
    }
    const updated = await client.updateRecommendationSettings(input)

    const [putUrl, putInit] = fetchMock.mock.calls[1]!
    expect(putUrl).toBe('http://api.test/api/v1/admin/recommendations/settings')
    expect(putInit?.method).toBe('PUT')
    expect(authHeader(putInit)).toBe('Bearer access-1')
    expect(new Headers(putInit?.headers).get('Content-Type')).toBe('application/json')
    expect(JSON.parse(String(putInit?.body))).toEqual({
      graph_discovery_weight: 9,
      familiar_weight: 3,
      social_weight: 2,
      exploration_weight: 1,
      decay_lambda: 0.05,
      profile_horizon_days: 90,
      recent_played_hours: 48,
      familiar_unplayed_hours: 168,
      skip_window_minutes: 15,
      skip_penalty_multiplier: 0.25,
      cold_start_min_positive: 3,
      anti_clump_window: 4,
    })
    expect(updated.graphDiscoveryWeight).toBe(9)
    expect(updated.updatedAt).toBe('2027-01-02T09:00:00Z')
    expect(updated.updatedByUsername).toBe('admin2')
  })

  it('downloads listening CSV with auth and parses quoted Content-Disposition names', async () => {
    const fetchMock = vi.fn<FetchFn>().mockResolvedValueOnce(
      new Response('event_id,event_type\n1,skip\n', {
        status: 200,
        headers: {
          'Content-Type': 'text/csv',
          'Content-Disposition': 'attachment; filename="my-listening.csv"',
        },
      }),
    )
    const store = new MemorySessionStore()
    store.saved = adminSession
    const { client } = createClient(fetchMock, store)
    client.restoreSession()

    const file = await client.downloadListeningExport(7)

    const [url, init] = fetchMock.mock.calls[0]!
    expect(url).toBe('http://api.test/api/v1/admin/listening/export?days=7&format=csv')
    expect(authHeader(init)).toBe('Bearer access-1')
    expect(file.filename).toBe('my-listening.csv')
    expect(await file.blob.text()).toBe('event_id,event_type\n1,skip\n')
  })

  it('downloads recommendation CSV, supports UTF-8 filename* and safe fallbacks', async () => {
    const fetchMock = vi
      .fn<FetchFn>()
      .mockResolvedValueOnce(
        new Response('shown_at\n', {
          status: 200,
          headers: {
            'Content-Type': 'text/csv',
            'Content-Disposition':
              "attachment; filename=\"fallback.csv\"; filename*=UTF-8''%D1%81%D1%82%D0%B0%D1%82%D0%B8%D1%81%D1%82%D0%B8%D0%BA%D0%B0.csv",
          },
        }),
      )
      .mockResolvedValueOnce(new Response('id\n', { status: 200 }))
      .mockResolvedValueOnce(new Response('shown_at\n', { status: 200 }))
    const store = new MemorySessionStore()
    store.saved = adminSession
    const { client } = createClient(fetchMock, store)
    client.restoreSession()

    const recommendations = await client.downloadRecommendationExport(30)
    const [recUrl, recInit] = fetchMock.mock.calls[0]!
    expect(recUrl).toBe(
      'http://api.test/api/v1/admin/recommendations/export?days=30&format=csv',
    )
    expect(authHeader(recInit)).toBe('Bearer access-1')
    expect(recommendations.filename).toBe('статистика.csv')

    const listening = await client.downloadListeningExport(7)
    expect(listening.filename).toBe('listening-7d.csv')

    const recommendationsFallback = await client.downloadRecommendationExport(30)
    expect(recommendationsFallback.filename).toBe('recommendations-30d.csv')
  })

  it('refreshes once for binary exports and surfaces JSON errors as ApiError', async () => {
    let exportCalls = 0
    let refreshCalls = 0
    const fetchMock = vi.fn<FetchFn>().mockImplementation(async (input, init) => {
      const url = String(input)
      if (url.endsWith('/api/v1/auth/refresh')) {
        refreshCalls += 1
        expect(authHeader(init)).toBeNull()
        return jsonResponse({ access_token: 'access-2', refresh_token: 'refresh-2' })
      }
      if (url.includes('/api/v1/admin/listening/export')) {
        exportCalls += 1
        if (authHeader(init) === 'Bearer access-1') {
          return errorResponse(401, 'UNAUTHORIZED', 'Unauthorized')
        }
        expect(authHeader(init)).toBe('Bearer access-2')
        return new Response('id,event_type\n', {
          status: 200,
          headers: {
            'Content-Type': 'text/csv',
            'Content-Disposition': 'attachment; filename="fresh.csv"',
          },
        })
      }
      if (url.includes('/api/v1/admin/recommendations/export')) {
        return errorResponse(400, 'VALIDATION_ERROR', 'days must be valid')
      }
      throw new Error(`Unexpected URL ${url}`)
    })
    const store = new MemorySessionStore()
    store.saved = { ...adminSession }
    const { client } = createClient(fetchMock, store)
    client.restoreSession()

    const file = await client.downloadListeningExport(7)
    expect(refreshCalls).toBe(1)
    expect(exportCalls).toBe(2)
    expect(file.filename).toBe('fresh.csv')
    expect(store.saved?.accessToken).toBe('access-2')
    expect(store.saved?.refreshToken).toBe('refresh-2')

    const blobSpy = vi.spyOn(Response.prototype, 'blob')
    const error = await client
      .downloadRecommendationExport(0)
      .catch((caught: unknown) => caught)
    expect(error).toBeInstanceOf(ApiError)
    expect((error as ApiError).status).toBe(400)
    expect((error as ApiError).code).toBe('VALIDATION_ERROR')
    expect((error as ApiError).message).toBe('days must be valid')
    expect(blobSpy).not.toHaveBeenCalled()
  })

  it('loads a paginated invite list and maps nullable fields', async () => {
    const fetchMock = vi.fn<FetchFn>().mockResolvedValueOnce(jsonResponse(invitePageDto()))
    const store = new MemorySessionStore()
    store.saved = adminSession
    const { client } = createClient(fetchMock, store)
    client.restoreSession()

    const page = await client.getInvites(20, 0)

    const [url] = fetchMock.mock.calls[0]!
    expect(url).toBe('http://api.test/api/v1/admin/invites?limit=20&offset=0')
    expect(page.total).toBe(3)
    expect(page.items).toHaveLength(2)
    expect(page.items[0]).toMatchObject({
      code: 'INV-ACTIVE',
      status: 'active',
      usedByUsername: null,
      usedAt: null,
    })
    expect(page.items[1]).toMatchObject({
      code: 'INV-USED',
      status: 'used',
      usedByUsername: 'alice',
      usedAt: '2027-01-02T09:15:00Z',
    })
  })

  it('creates an invite and maps the response to an active invite', async () => {
    const fetchMock = vi
      .fn<FetchFn>()
      .mockResolvedValueOnce(
        jsonResponse({ code: 'INV-NEW', expires_at: '2027-01-08T12:00:00Z' }, 201),
      )
    const store = new MemorySessionStore()
    store.saved = adminSession
    const { client } = createClient(fetchMock, store)
    client.restoreSession()

    const invite = await client.createInvite(168)

    const [url, init] = fetchMock.mock.calls[0]!
    expect(url).toBe('http://api.test/api/v1/invites')
    expect(init?.method).toBe('POST')
    expect(authHeader(init)).toBe('Bearer access-1')
    expect(JSON.parse(String(init?.body))).toEqual({ expires_in_hours: 168 })
    expect(invite).toMatchObject({
      code: 'INV-NEW',
      status: 'active',
      expiresAt: '2027-01-08T12:00:00Z',
      createdByUsername: 'root',
    })
  })

  it('refreshes an expired access token once for parallel requests', async () => {
    let refreshCalls = 0
    const fetchMock = vi.fn<FetchFn>().mockImplementation(async (input, init) => {
      const url = String(input)
      const auth = authHeader(init)
      if (url.endsWith('/api/v1/auth/refresh')) {
        refreshCalls += 1
        expect(auth).toBeNull()
        expect(JSON.parse(String(init?.body))).toEqual({ refresh_token: 'refresh-1' })
        return jsonResponse({ access_token: 'access-2', refresh_token: 'refresh-2' })
      }
      if (auth === 'Bearer access-1') {
        return errorResponse(401, 'UNAUTHORIZED', 'Unauthorized')
      }
      expect(auth).toBe('Bearer access-2')
      if (url.includes('/admin/overview')) return jsonResponse(overviewDto(7))
      if (url.includes('/admin/invites')) return jsonResponse(invitePageDto())
      throw new Error(`Unexpected URL ${url}`)
    })
    const store = new MemorySessionStore()
    store.saved = { ...adminSession }
    const { client } = createClient(fetchMock, store)
    client.restoreSession()

    const [overview, page] = await Promise.all([
      client.getOverview(7),
      client.getInvites(20, 0),
    ])

    expect(refreshCalls).toBe(1)
    expect(overview.summary.totalEvents).toBe(20)
    expect(page.items).toHaveLength(2)
    expect(store.saved?.accessToken).toBe('access-2')
    expect(store.saved?.refreshToken).toBe('refresh-2')
    expect(store.saved?.user.username).toBe('root')
  })

  it('clears the session and notifies listeners when refresh is rejected', async () => {
    const fetchMock = vi.fn<FetchFn>().mockImplementation(async (input) => {
      const url = String(input)
      if (url.endsWith('/api/v1/auth/refresh')) {
        return errorResponse(401, 'INVALID_REFRESH_TOKEN', 'invalid')
      }
      return errorResponse(401, 'UNAUTHORIZED', 'Unauthorized')
    })
    const store = new MemorySessionStore()
    store.saved = { ...adminSession }
    const { client } = createClient(fetchMock, store)
    client.restoreSession()
    const listener = vi.fn()
    client.onSessionInvalidated(listener)

    const error = await client.getOverview(30).catch((caught: unknown) => caught)

    expect(error).toBeInstanceOf(ApiError)
    expect((error as ApiError).code).toBe('SESSION_EXPIRED')
    expect(store.saved).toBeNull()
    expect(listener).toHaveBeenCalledTimes(1)
    expect(client.restoreSession()).toBeNull()
  })

  it('does not invalidate a new login when an old refresh finishes late', async () => {
    let resolveRefresh!: (response: Response) => void
    const refreshResponse = new Promise<Response>((resolve) => {
      resolveRefresh = resolve
    })
    let refreshRequested = false
    const fetchMock = vi.fn<FetchFn>().mockImplementation(async (input, init) => {
      const url = String(input)
      const auth = authHeader(init)
      if (url.includes('/api/v1/admin/overview')) {
        if (auth === 'Bearer access-1') {
          return errorResponse(401, 'UNAUTHORIZED', 'Unauthorized')
        }
        if (auth === 'Bearer access-2') return jsonResponse(overviewDto(7))
        throw new Error(`Unexpected auth header ${auth}`)
      }
      if (url.endsWith('/api/v1/auth/refresh')) {
        refreshRequested = true
        return refreshResponse
      }
      if (url.endsWith('/api/v1/auth/login')) {
        return jsonResponse({
          user: { id: 'a1', username: 'root', role: 'admin' },
          access_token: 'access-2',
          refresh_token: 'refresh-2',
        })
      }
      throw new Error(`Unexpected URL ${url}`)
    })
    const store = new MemorySessionStore()
    store.saved = { ...adminSession }
    const { client } = createClient(fetchMock, store)
    client.restoreSession()
    const listener = vi.fn()
    client.onSessionInvalidated(listener)

    const staleRequest = client.getOverview(7).catch((caught: unknown) => caught)
    await vi.waitFor(() => expect(refreshRequested).toBe(true))

    client.logout()
    await client.login('root', 'new-password')
    const freshOverview = await client.getOverview(7)
    resolveRefresh(errorResponse(401, 'INVALID_REFRESH_TOKEN', 'expired'))

    const staleError = await staleRequest
    expect(staleError).toBeInstanceOf(ApiError)
    expect(freshOverview.summary.totalEvents).toBe(20)
    expect(store.saved?.accessToken).toBe('access-2')
    expect(store.saved?.refreshToken).toBe('refresh-2')
    expect(listener).not.toHaveBeenCalled()
  })

  it('parses API errors and wraps network failures', async () => {
    const fetchMock = vi
      .fn<FetchFn>()
      .mockResolvedValueOnce(errorResponse(403, 'FORBIDDEN', 'Forbidden'))
      .mockRejectedValueOnce(new TypeError('Failed to fetch'))
    const store = new MemorySessionStore()
    store.saved = { ...adminSession }
    const { client } = createClient(fetchMock, store)
    client.restoreSession()

    const forbidden = await client.getOverview(30).catch((caught: unknown) => caught)
    expect(forbidden).toBeInstanceOf(ApiError)
    expect((forbidden as ApiError).status).toBe(403)
    expect((forbidden as ApiError).code).toBe('FORBIDDEN')
    expect((forbidden as ApiError).message).toBe('Forbidden')

    const network = await client.getOverview(30).catch((caught: unknown) => caught)
    expect(network).toBeInstanceOf(ApiError)
    expect((network as ApiError).status).toBe(0)
    expect((network as ApiError).code).toBe('NETWORK_ERROR')
  })

  it('rethrows aborted requests without converting them to network errors', async () => {
    const abortError = new DOMException('Aborted', 'AbortError')
    const fetchMock = vi.fn<FetchFn>().mockRejectedValueOnce(abortError)
    const store = new MemorySessionStore()
    store.saved = { ...adminSession }
    const { client } = createClient(fetchMock, store)
    client.restoreSession()

    const error = await client.getOverview(30).catch((caught: unknown) => caught)

    expect(error).toBe(abortError)
    expect(isAbortError(error)).toBe(true)
  })

  it('browser session store round-trips, rejects malformed data and clears', () => {
    const storage = window.sessionStorage
    storage.clear()
    const store = new BrowserSessionStore(storage)
    expect(store.load()).toBeNull()
    store.save(adminSession)
    expect(store.load()).toEqual(adminSession)

    storage.setItem('music-player.admin.session.v1', '{broken')
    expect(store.load()).toBeNull()
    expect(storage.getItem('music-player.admin.session.v1')).toBeNull()
  })
})
