export interface AdminUser {
  id: string
  username: string
  role: string
}

export interface StoredSession {
  accessToken: string
  refreshToken: string
  user: AdminUser
}

export interface AdminPeriod {
  days: number
  from: string
  to: string
}

export interface AdminSummary {
  totalUsers: number
  newUsers: number
  activeListeners: number
  totalEvents: number
  playComplete: number
  skips: number
  repeats: number
  likes: number
  dislikes: number
  completionRate: number
  skipRate: number
  listeningMinutes: number
  totalTracks: number
  totalPlaylists: number
}

export interface DailyListeningStat {
  date: string
  events: number
  activeListeners: number
  playComplete: number
  skips: number
  repeats: number
  likes: number
  dislikes: number
  listeningMinutes: number
}

export interface HourlyListeningStat {
  hour: number
  events: number
  activeListeners: number
  listeningMinutes: number
}

export interface ListeningEventTypeStat {
  eventType: string
  count: number
  share: number
}

export interface TopTrackStat {
  trackId: string
  artist: string
  title: string
  events: number
  playComplete: number
  skips: number
  repeats: number
  likes: number
  dislikes: number
  uniqueListeners: number
  listeningMinutes: number
}

export interface TopArtistStat {
  artist: string
  events: number
  playComplete: number
  skips: number
  uniqueListeners: number
  listeningMinutes: number
}

export interface AdminOverview {
  generatedAt: string
  period: AdminPeriod
  summary: AdminSummary
  daily: DailyListeningStat[]
  hourly: HourlyListeningStat[]
  eventTypes: ListeningEventTypeStat[]
  topTracks: TopTrackStat[]
  topArtists: TopArtistStat[]
}

export interface AdminListeningEvent {
  id: number
  createdAt: string
  userId: string
  username: string
  trackId: string
  artist: string
  title: string
  eventType: string
  listenPercent: number
  recommendationId: string | null
}

export interface AdminListeningEventPage {
  items: AdminListeningEvent[]
  total: number
  limit: number
  offset: number
}

export interface RecommendationSummary {
  impressions: number
  uniqueUsers: number
  uniqueTracks: number
  playComplete: number
  skips: number
  likes: number
  dislikes: number
  completionRate: number
  skipRate: number
  likeRate: number
}

export interface RecommendationDailyStat {
  date: string
  impressions: number
  playComplete: number
  skips: number
  likes: number
  dislikes: number
}

export interface RecommendationGroupStat {
  sourceBucket: string
  graphProvider: string
  impressions: number
  playComplete: number
  skips: number
  likes: number
  dislikes: number
  completionRate: number
  skipRate: number
  likeRate: number
}

export interface RecommendationTopTrackStat {
  trackId: string | null
  artist: string
  title: string
  impressions: number
  playComplete: number
  skips: number
  likes: number
  dislikes: number
  completionRate: number
  skipRate: number
  likeRate: number
  averageRank: number
}

export interface RecommendationStats {
  generatedAt: string
  period: AdminPeriod
  days: number
  summary: RecommendationSummary
  daily: RecommendationDailyStat[]
  groups: RecommendationGroupStat[]
  topTracks: RecommendationTopTrackStat[]
}

export interface RecommendationSettings {
  graphDiscoveryWeight: number
  familiarWeight: number
  socialWeight: number
  explorationWeight: number
  decayLambda: number
  profileHorizonDays: number
  recentPlayedHours: number
  familiarUnplayedHours: number
  skipWindowMinutes: number
  skipPenaltyMultiplier: number
  coldStartMinPositive: number
  antiClumpWindow: number
  updatedAt: string
  updatedByUsername: string
}

export type RecommendationSettingsInput = Omit<
  RecommendationSettings,
  'updatedAt' | 'updatedByUsername'
>

export interface DownloadedFile {
  blob: Blob
  filename: string
}

export interface AdminInvite {
  code: string
  status: string
  createdByUsername: string
  usedByUsername: string | null
  expiresAt: string
  usedAt: string | null
  createdAt: string
}

export interface AdminInvitePage {
  items: AdminInvite[]
  total: number
  limit: number
  offset: number
}

export interface AdminApi {
  getOverview(days: number, signal?: AbortSignal): Promise<AdminOverview>
  getListeningEvents(
    days: number,
    limit: number,
    offset: number,
    eventType?: string,
    search?: string,
    signal?: AbortSignal,
  ): Promise<AdminListeningEventPage>
  downloadListeningExport(days: number, signal?: AbortSignal): Promise<DownloadedFile>
  getRecommendationStats(days: number, signal?: AbortSignal): Promise<RecommendationStats>
  getRecommendationSettings(signal?: AbortSignal): Promise<RecommendationSettings>
  updateRecommendationSettings(
    input: RecommendationSettingsInput,
    signal?: AbortSignal,
  ): Promise<RecommendationSettings>
  downloadRecommendationExport(days: number, signal?: AbortSignal): Promise<DownloadedFile>
  getInvites(limit: number, offset: number, signal?: AbortSignal): Promise<AdminInvitePage>
  createInvite(expiresInHours: number): Promise<AdminInvite>
}

export interface AdminClientContract extends AdminApi {
  restoreSession(): StoredSession | null
  verifySession(signal?: AbortSignal): Promise<StoredSession>
  login(username: string, password: string): Promise<StoredSession>
  logout(): void
  onSessionInvalidated(listener: () => void): () => void
}
