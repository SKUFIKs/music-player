import { describe, expect, it, vi } from 'vitest'
import {
  ApiError,
  ApiClient,
  BrowserSessionStore,
  isAbortError,
  type SessionStore,
} from './client'
import type { StoredSession } from './types'
import { adminSession, invitePageDto, overviewDto } from '../test/fixtures'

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
