import type {
  AdminApi,
  AdminClientContract,
  AdminInvite,
  AdminInvitePage,
  AdminListeningEvent,
  AdminListeningEventPage,
  AdminOverview,
  AdminUser,
  DownloadedFile,
  RecommendationSettings,
  RecommendationSettingsInput,
  RecommendationStats,
  StoredSession,
} from './types'

const SESSION_KEY = 'music-player.admin.session.v1'

export class ApiError extends Error {
  readonly status: number
  readonly code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

export function isAbortError(error: unknown): boolean {
  return (
    typeof error === 'object' &&
    error !== null &&
    'name' in error &&
    (error as { name?: unknown }).name === 'AbortError'
  )
}

export function errorMessage(error: unknown, fallback: string): string {
  if (error instanceof ApiError && error.message.trim()) return error.message
  if (error instanceof Error && error.message.trim()) return error.message
  return fallback
}

export interface SessionStore {
  load(): StoredSession | null
  save(session: StoredSession): void
  clear(): void
}

export class BrowserSessionStore implements SessionStore {
  private readonly storage: Storage

  constructor(storage: Storage = window.sessionStorage) {
    this.storage = storage
  }

  load(): StoredSession | null {
    try {
      const raw = this.storage.getItem(SESSION_KEY)
      if (!raw) return null
      const value = JSON.parse(raw) as Partial<StoredSession>
      if (
        typeof value.accessToken !== 'string' ||
        typeof value.refreshToken !== 'string' ||
        !value.user ||
        typeof value.user.id !== 'string' ||
        typeof value.user.username !== 'string' ||
        typeof value.user.role !== 'string'
      ) {
        this.clear()
        return null
      }
      return value as StoredSession
    } catch {
      this.clear()
      return null
    }
  }

  save(session: StoredSession): void {
    try {
      this.storage.setItem(SESSION_KEY, JSON.stringify(session))
    } catch {
      // Private mode or storage quota can reject writes; the in-memory session still works.
    }
  }

  clear(): void {
    try {
      this.storage.removeItem(SESSION_KEY)
    } catch {
      // Nothing else to clear.
    }
  }
}

interface ApiClientOptions {
  baseUrl?: string
  fetchImpl?: typeof fetch
  store?: SessionStore
}

interface ErrorEnvelope {
  error?: {
    code?: string
    message?: string
  }
}

interface AuthResponseDto {
  user: AdminUser
  access_token: string
  refresh_token: string
}

interface TokenPairDto {
  access_token: string
  refresh_token: string
}

interface OverviewDto {
  generated_at: string
  period: { days: number; from: string; to: string }
  summary: {
    total_users: number
    new_users: number
    active_listeners: number
    total_events: number
    play_complete: number
    skips: number
    repeats: number
    likes: number
    dislikes: number
    completion_rate: number
    skip_rate: number
    listening_minutes: number
    total_tracks: number
    total_playlists: number
  }
  daily: Array<{
    date: string
    events: number
    active_listeners: number
    play_complete: number
    skips: number
    repeats: number
    likes: number
    dislikes: number
    listening_minutes: number
  }>
  hourly: Array<{
    hour: number
    events: number
    active_listeners: number
    listening_minutes: number
  }>
  event_types: Array<{
    event_type: string
    count: number
    share: number
  }>
  top_tracks: Array<{
    track_id: string
    artist: string
    title: string
    events: number
    play_complete: number
    skips: number
    repeats: number
    likes: number
    dislikes: number
    unique_listeners: number
    listening_minutes: number
  }>
  top_artists: Array<{
    artist: string
    events: number
    play_complete: number
    skips: number
    unique_listeners: number
    listening_minutes: number
  }>
}

interface InviteDto {
  code: string
  status: string
  created_by_username: string
  used_by_username: string | null
  expires_at: string
  used_at: string | null
  created_at: string
}

interface InvitePageDto {
  items: InviteDto[]
  total: number
  limit: number
  offset: number
}

interface ListeningEventDto {
  id: number
  created_at: string
  user_id: string
  username: string
  track_id: string
  artist: string
  title: string
  event_type: string
  listen_percent: number
  recommendation_id: string | null
}

interface ListeningEventPageDto {
  items: ListeningEventDto[]
  total: number
  limit: number
  offset: number
}

interface RecommendationStatsSummaryDto {
  impressions: number
  unique_users: number
  unique_tracks: number
  play_complete: number
  skips: number
  likes: number
  dislikes: number
  completion_rate: number
  skip_rate: number
  like_rate: number
}

interface RecommendationStatsDto {
  generated_at: string
  period: { days: number; from: string; to: string }
  days: number
  summary: RecommendationStatsSummaryDto
  daily: Array<{
    date: string
    impressions: number
    play_complete: number
    skips: number
    likes: number
    dislikes: number
  }>
  groups: Array<{
    source_bucket: string
    graph_provider: string
    impressions: number
    play_complete: number
    skips: number
    likes: number
    dislikes: number
    completion_rate: number
    skip_rate: number
    like_rate: number
  }>
  top_tracks: Array<{
    track_id: string | null
    artist: string
    title: string
    impressions: number
    play_complete: number
    skips: number
    likes: number
    dislikes: number
    completion_rate: number
    skip_rate: number
    like_rate: number
    average_rank: number
  }>
}

interface RecommendationSettingsDto {
  graph_discovery_weight: number
  familiar_weight: number
  social_weight: number
  exploration_weight: number
  decay_lambda: number
  profile_horizon_days: number
  recent_played_hours: number
  familiar_unplayed_hours: number
  skip_window_minutes: number
  skip_penalty_multiplier: number
  cold_start_min_positive: number
  anti_clump_window: number
  updated_at: string
  updated_by_username: string
}

interface RecommendationSettingsEnvelopeDto {
  settings: RecommendationSettingsDto
}

function mapOverview(dto: OverviewDto): AdminOverview {
  return {
    generatedAt: dto.generated_at,
    period: {
      days: dto.period.days,
      from: dto.period.from,
      to: dto.period.to,
    },
    summary: {
      totalUsers: dto.summary.total_users,
      newUsers: dto.summary.new_users,
      activeListeners: dto.summary.active_listeners,
      totalEvents: dto.summary.total_events,
      playComplete: dto.summary.play_complete,
      skips: dto.summary.skips,
      repeats: dto.summary.repeats,
      likes: dto.summary.likes,
      dislikes: dto.summary.dislikes,
      completionRate: dto.summary.completion_rate,
      skipRate: dto.summary.skip_rate,
      listeningMinutes: dto.summary.listening_minutes,
      totalTracks: dto.summary.total_tracks,
      totalPlaylists: dto.summary.total_playlists,
    },
    daily: dto.daily.map((item) => ({
      date: item.date,
      events: item.events,
      activeListeners: item.active_listeners,
      playComplete: item.play_complete,
      skips: item.skips,
      repeats: item.repeats,
      likes: item.likes,
      dislikes: item.dislikes,
      listeningMinutes: item.listening_minutes,
    })),
    hourly: dto.hourly.map((item) => ({
      hour: item.hour,
      events: item.events,
      activeListeners: item.active_listeners,
      listeningMinutes: item.listening_minutes,
    })),
    eventTypes: dto.event_types.map((item) => ({
      eventType: item.event_type,
      count: item.count,
      share: item.share,
    })),
    topTracks: dto.top_tracks.map((item) => ({
      trackId: item.track_id,
      artist: item.artist,
      title: item.title,
      events: item.events,
      playComplete: item.play_complete,
      skips: item.skips,
      repeats: item.repeats,
      likes: item.likes,
      dislikes: item.dislikes,
      uniqueListeners: item.unique_listeners,
      listeningMinutes: item.listening_minutes,
    })),
    topArtists: dto.top_artists.map((item) => ({
      artist: item.artist,
      events: item.events,
      playComplete: item.play_complete,
      skips: item.skips,
      uniqueListeners: item.unique_listeners,
      listeningMinutes: item.listening_minutes,
    })),
  }
}

function mapInvite(dto: InviteDto): AdminInvite {
  return {
    code: dto.code,
    status: dto.status,
    createdByUsername: dto.created_by_username,
    usedByUsername: dto.used_by_username,
    expiresAt: dto.expires_at,
    usedAt: dto.used_at,
    createdAt: dto.created_at,
  }
}

function mapListeningEvent(dto: ListeningEventDto): AdminListeningEvent {
  return {
    id: dto.id,
    createdAt: dto.created_at,
    userId: dto.user_id,
    username: dto.username,
    trackId: dto.track_id,
    artist: dto.artist,
    title: dto.title,
    eventType: dto.event_type,
    listenPercent: dto.listen_percent,
    recommendationId: dto.recommendation_id,
  }
}

function mapRecommendationStats(dto: RecommendationStatsDto): RecommendationStats {
  return {
    generatedAt: dto.generated_at,
    period: {
      days: dto.period.days,
      from: dto.period.from,
      to: dto.period.to,
    },
    days: dto.days,
    summary: {
      impressions: dto.summary.impressions,
      uniqueUsers: dto.summary.unique_users,
      uniqueTracks: dto.summary.unique_tracks,
      playComplete: dto.summary.play_complete,
      skips: dto.summary.skips,
      likes: dto.summary.likes,
      dislikes: dto.summary.dislikes,
      completionRate: dto.summary.completion_rate,
      skipRate: dto.summary.skip_rate,
      likeRate: dto.summary.like_rate,
    },
    daily: dto.daily.map((item) => ({
      date: item.date,
      impressions: item.impressions,
      playComplete: item.play_complete,
      skips: item.skips,
      likes: item.likes,
      dislikes: item.dislikes,
    })),
    groups: dto.groups.map((item) => ({
      sourceBucket: item.source_bucket,
      graphProvider: item.graph_provider,
      impressions: item.impressions,
      playComplete: item.play_complete,
      skips: item.skips,
      likes: item.likes,
      dislikes: item.dislikes,
      completionRate: item.completion_rate,
      skipRate: item.skip_rate,
      likeRate: item.like_rate,
    })),
    topTracks: dto.top_tracks.map((item) => ({
      trackId: item.track_id,
      artist: item.artist,
      title: item.title,
      impressions: item.impressions,
      playComplete: item.play_complete,
      skips: item.skips,
      likes: item.likes,
      dislikes: item.dislikes,
      completionRate: item.completion_rate,
      skipRate: item.skip_rate,
      likeRate: item.like_rate,
      averageRank: item.average_rank,
    })),
  }
}

function mapRecommendationSettings(dto: RecommendationSettingsDto): RecommendationSettings {
  return {
    graphDiscoveryWeight: dto.graph_discovery_weight,
    familiarWeight: dto.familiar_weight,
    socialWeight: dto.social_weight,
    explorationWeight: dto.exploration_weight,
    decayLambda: dto.decay_lambda,
    profileHorizonDays: dto.profile_horizon_days,
    recentPlayedHours: dto.recent_played_hours,
    familiarUnplayedHours: dto.familiar_unplayed_hours,
    skipWindowMinutes: dto.skip_window_minutes,
    skipPenaltyMultiplier: dto.skip_penalty_multiplier,
    coldStartMinPositive: dto.cold_start_min_positive,
    antiClumpWindow: dto.anti_clump_window,
    updatedAt: dto.updated_at,
    updatedByUsername: dto.updated_by_username,
  }
}

function sanitizeFilename(value: string, fallback: string): string {
  const cleaned = value.replace(/[\r\n]/g, '').trim()
  if (!cleaned || cleaned === '.' || cleaned === '..') return fallback
  const basename = cleaned.split(/[\\/]/).at(-1)?.trim()
  if (!basename || basename === '.' || basename === '..') return fallback
  return basename
}

function parseContentDispositionFilename(header: string | null, fallback: string): string {
  if (!header) return fallback

  const extended = /(?:^|;)\s*filename\*\s*=\s*UTF-8''([^;]+)/i.exec(header)
  if (extended?.[1]) {
    let raw = extended[1].trim()
    if (raw.length >= 2 && raw.startsWith('"') && raw.endsWith('"')) {
      raw = raw.slice(1, -1)
    }
    try {
      const decoded = decodeURIComponent(raw)
      if (decoded) return sanitizeFilename(decoded, fallback)
    } catch {
      // Fall through to the plain filename parameter.
    }
  }

  const quoted = /(?:^|;)\s*filename\s*=\s*"((?:[^"\\]|\\.)*)"/i.exec(header)
  if (quoted?.[1]) {
    const decoded = quoted[1].replace(/\\(.)/g, '$1')
    if (decoded) return sanitizeFilename(decoded, fallback)
  }

  const plain = /(?:^|;)\s*filename\s*=\s*([^;]+)/i.exec(header)
  if (plain?.[1]) {
    let raw = plain[1].trim()
    if (raw.length >= 2 && raw.startsWith('"') && raw.endsWith('"')) {
      raw = raw.slice(1, -1)
    }
    if (raw) return sanitizeFilename(raw, fallback)
  }

  return fallback
}

export class ApiClient implements AdminApi, AdminClientContract {
  private readonly baseUrl: string
  private readonly fetchImpl: typeof fetch
  private readonly store: SessionStore
  private session: StoredSession | null = null
  private sessionGeneration = 0
  private refreshState: { generation: number; promise: Promise<string> } | null = null
  private readonly invalidatedListeners = new Set<() => void>()

  constructor(options: ApiClientOptions = {}) {
    this.baseUrl = (options.baseUrl ?? import.meta.env.VITE_API_BASE_URL ?? '').replace(
      /\/+$/,
      '',
    )
    this.fetchImpl = options.fetchImpl ?? ((input, init) => fetch(input, init))
    this.store = options.store ?? new BrowserSessionStore()
  }

  restoreSession(): StoredSession | null {
    const stored = this.store.load()
    if (!stored || stored.user.role.toLowerCase() !== 'admin') {
      this.session = null
      this.store.clear()
      return null
    }
    this.session = stored
    this.sessionGeneration += 1
    return stored
  }

  async verifySession(signal?: AbortSignal): Promise<StoredSession> {
    const user = await this.request<AdminUser>('/api/v1/me', { signal })
    if (user.role.toLowerCase() !== 'admin') {
      this.invalidateSession()
      throw new ApiError(403, 'ADMIN_REQUIRED', 'Недостаточно прав: требуется роль admin.')
    }
    const current = this.requireSession()
    const updated: StoredSession = { ...current, user }
    this.session = updated
    this.store.save(updated)
    return updated
  }

  async login(username: string, password: string): Promise<StoredSession> {
    const response = await this.fetchRaw('/api/v1/auth/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        username,
        password,
        device_name: 'Web Admin',
      }),
    })
    if (!response.ok) throw await this.toApiError(response)

    const dto = (await response.json()) as AuthResponseDto
    if (dto.user.role.toLowerCase() !== 'admin') {
      throw new ApiError(
        403,
        'ADMIN_REQUIRED',
        'Недостаточно прав: вход разрешён только администратору.',
      )
    }
    const session: StoredSession = {
      accessToken: dto.access_token,
      refreshToken: dto.refresh_token,
      user: {
        id: dto.user.id,
        username: dto.user.username,
        role: dto.user.role,
      },
    }
    this.session = session
    this.sessionGeneration += 1
    this.refreshState = null
    this.store.save(session)
    return session
  }

  logout(): void {
    this.session = null
    this.sessionGeneration += 1
    this.refreshState = null
    this.store.clear()
  }

  onSessionInvalidated(listener: () => void): () => void {
    this.invalidatedListeners.add(listener)
    return () => {
      this.invalidatedListeners.delete(listener)
    }
  }

  async getOverview(days: number, signal?: AbortSignal): Promise<AdminOverview> {
    const dto = await this.request<OverviewDto>(
      `/api/v1/admin/overview?days=${encodeURIComponent(days)}`,
      { signal },
    )
    return mapOverview(dto)
  }

  async getListeningEvents(
    days: number,
    limit: number,
    offset: number,
    eventType?: string,
    search?: string,
    signal?: AbortSignal,
  ): Promise<AdminListeningEventPage> {
    const query = new URLSearchParams({
      days: String(days),
      limit: String(limit),
      offset: String(offset),
    })
    const normalizedType = eventType?.trim()
    if (normalizedType) query.set('event_type', normalizedType)
    const normalizedSearch = search?.trim()
    if (normalizedSearch) query.set('search', normalizedSearch)

    const dto = await this.request<ListeningEventPageDto>(
      `/api/v1/admin/listening/events?${query}`,
      { signal },
    )
    return {
      items: dto.items.map(mapListeningEvent),
      total: dto.total,
      limit: dto.limit,
      offset: dto.offset,
    }
  }

  async downloadListeningExport(days: number, signal?: AbortSignal): Promise<DownloadedFile> {
    return this.downloadFile(
      `/api/v1/admin/listening/export?days=${encodeURIComponent(days)}&format=csv`,
      signal,
      `listening-${days}d.csv`,
    )
  }

  async getRecommendationStats(
    days: number,
    signal?: AbortSignal,
  ): Promise<RecommendationStats> {
    const dto = await this.request<RecommendationStatsDto>(
      `/api/v1/admin/recommendations/stats?days=${encodeURIComponent(days)}`,
      { signal },
    )
    return mapRecommendationStats(dto)
  }

  async getRecommendationSettings(signal?: AbortSignal): Promise<RecommendationSettings> {
    const dto = await this.request<RecommendationSettingsEnvelopeDto>(
      '/api/v1/admin/recommendations/settings',
      { signal },
    )
    return mapRecommendationSettings(dto.settings)
  }

  async updateRecommendationSettings(
    input: RecommendationSettingsInput,
    signal?: AbortSignal,
  ): Promise<RecommendationSettings> {
    const body = {
      graph_discovery_weight: input.graphDiscoveryWeight,
      familiar_weight: input.familiarWeight,
      social_weight: input.socialWeight,
      exploration_weight: input.explorationWeight,
      decay_lambda: input.decayLambda,
      profile_horizon_days: input.profileHorizonDays,
      recent_played_hours: input.recentPlayedHours,
      familiar_unplayed_hours: input.familiarUnplayedHours,
      skip_window_minutes: input.skipWindowMinutes,
      skip_penalty_multiplier: input.skipPenaltyMultiplier,
      cold_start_min_positive: input.coldStartMinPositive,
      anti_clump_window: input.antiClumpWindow,
    }
    const dto = await this.request<RecommendationSettingsEnvelopeDto>(
      '/api/v1/admin/recommendations/settings',
      {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
        signal,
      },
    )
    return mapRecommendationSettings(dto.settings)
  }

  async downloadRecommendationExport(
    days: number,
    signal?: AbortSignal,
  ): Promise<DownloadedFile> {
    return this.downloadFile(
      `/api/v1/admin/recommendations/export?days=${encodeURIComponent(days)}&format=csv`,
      signal,
      `recommendations-${days}d.csv`,
    )
  }

  async getInvites(
    limit: number,
    offset: number,
    signal?: AbortSignal,
  ): Promise<AdminInvitePage> {
    const query = new URLSearchParams({
      limit: String(limit),
      offset: String(offset),
    })
    const dto = await this.request<InvitePageDto>(`/api/v1/admin/invites?${query}`, {
      signal,
    })
    return {
      items: dto.items.map(mapInvite),
      total: dto.total,
      limit: dto.limit,
      offset: dto.offset,
    }
  }

  async createInvite(expiresInHours: number): Promise<AdminInvite> {
    const dto = await this.request<{
      code: string
      expires_at: string
    }>('/api/v1/invites', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ expires_in_hours: expiresInHours }),
    })
    return {
      code: dto.code,
      status: 'active',
      createdByUsername: this.session?.user.username ?? '',
      usedByUsername: null,
      expiresAt: dto.expires_at,
      usedAt: null,
      createdAt: '',
    }
  }

  private requireSession(): StoredSession {
    const session = this.session ?? this.restoreSession()
    if (!session) {
      throw new ApiError(401, 'UNAUTHORIZED', 'Требуется вход администратора.')
    }
    return session
  }

  private async request<T>(path: string, init: RequestInit = {}): Promise<T> {
    const response = await this.requestResponse(path, init)
    return this.parseSuccess<T>(response)
  }

  private async requestResponse(path: string, init: RequestInit): Promise<Response> {
    const session = this.requireSession()
    const response = await this.authenticatedFetch(path, init, session.accessToken)
    if (response.status !== 401) {
      if (!response.ok) throw await this.toApiError(response)
      return response
    }

    await response.body?.cancel()
    const refreshedToken = await this.refreshAccessToken(session.accessToken)
    const retry = await this.authenticatedFetch(path, init, refreshedToken)
    if (retry.status === 401) {
      await retry.body?.cancel()
      if (this.session?.accessToken === refreshedToken) {
        this.invalidateSession()
      }
      throw new ApiError(401, 'SESSION_EXPIRED', 'Сессия истекла. Войдите снова.')
    }
    if (!retry.ok) throw await this.toApiError(retry)
    return retry
  }

  private async downloadFile(
    path: string,
    signal: AbortSignal | undefined,
    fallbackFilename: string,
  ): Promise<DownloadedFile> {
    const response = await this.requestResponse(path, { signal })
    const blob = await response.blob()
    const filename = parseContentDispositionFilename(
      response.headers.get('Content-Disposition'),
      fallbackFilename,
    )
    return { blob, filename }
  }

  private authenticatedFetch(
    path: string,
    init: RequestInit,
    accessToken: string,
  ): Promise<Response> {
    const headers = new Headers(init.headers)
    headers.set('Authorization', `Bearer ${accessToken}`)
    return this.fetchRaw(path, { ...init, headers })
  }

  private async refreshAccessToken(failedAccessToken: string): Promise<string> {
    const current = this.requireSession()
    if (current.accessToken !== failedAccessToken) return current.accessToken
    const generation = this.sessionGeneration
    if (this.refreshState?.generation === generation) return this.refreshState.promise

    const refreshToken = current.refreshToken
    const pending = this.performRefresh(refreshToken, generation)
    const state = { generation, promise: pending }
    this.refreshState = state
    try {
      return await pending
    } finally {
      if (this.refreshState === state) this.refreshState = null
    }
  }

  private async performRefresh(refreshToken: string, generation: number): Promise<string> {
    const response = await this.fetchRaw('/api/v1/auth/refresh', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ refresh_token: refreshToken }),
    })
    if (!response.ok) {
      if ([400, 401, 403].includes(response.status)) {
        await response.body?.cancel()
        if (this.sessionGeneration === generation && this.session?.refreshToken === refreshToken) {
          this.invalidateSession()
        }
        throw new ApiError(401, 'SESSION_EXPIRED', 'Сессия истекла. Войдите снова.')
      }
      throw await this.toApiError(response)
    }

    const pair = (await response.json()) as TokenPairDto
    const active = this.session
    if (!active || active.refreshToken !== refreshToken || generation !== this.sessionGeneration) {
      throw new ApiError(401, 'SESSION_EXPIRED', 'Сессия завершена. Войдите снова.')
    }
    const updated: StoredSession = {
      ...active,
      accessToken: pair.access_token,
      refreshToken: pair.refresh_token,
    }
    this.session = updated
    this.store.save(updated)
    return updated.accessToken
  }

  private invalidateSession(): void {
    this.session = null
    this.sessionGeneration += 1
    this.refreshState = null
    this.store.clear()
    this.invalidatedListeners.forEach((listener) => listener())
  }

  private async fetchRaw(path: string, init: RequestInit): Promise<Response> {
    try {
      return await this.fetchImpl(`${this.baseUrl}${path}`, init)
    } catch (error) {
      if (isAbortError(error)) throw error
      throw new ApiError(
        0,
        'NETWORK_ERROR',
        'Не удалось связаться с сервером. Проверьте подключение и доступность API.',
      )
    }
  }

  private async parseSuccess<T>(response: Response): Promise<T> {
    if (response.status === 204) return undefined as T
    return (await response.json()) as T
  }

  private async toApiError(response: Response): Promise<ApiError> {
    let code = `HTTP_${response.status}`
    let message = `Ошибка запроса (${response.status}).`
    try {
      const payload = (await response.json()) as ErrorEnvelope
      if (payload.error?.code) code = payload.error.code
      if (payload.error?.message) message = payload.error.message
    } catch {
      // Non-JSON response; keep the generic message.
    }
    return new ApiError(response.status, code, message)
  }
}
