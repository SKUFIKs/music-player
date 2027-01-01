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

export interface AdminOverview {
  generatedAt: string
  period: AdminPeriod
  summary: AdminSummary
  daily: DailyListeningStat[]
  eventTypes: ListeningEventTypeStat[]
  topTracks: TopTrackStat[]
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
