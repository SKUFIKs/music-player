import type {
  AdminApi,
  AdminClientContract,
  AdminInvite,
  AdminInvitePage,
  AdminListeningEventPage,
  AdminOverview,
  DownloadedFile,
  RecommendationSettings,
  RecommendationSettingsInput,
  RecommendationStats,
  StoredSession,
} from '../api/types'
import {
  adminSession,
  makeInvite,
  makeInvitePage,
  makeListeningEventPage,
  makeOverview,
  makeRecommendationSettings,
  makeRecommendationStats,
} from './fixtures'

export class FakeAdminClient implements AdminClientContract, AdminApi {
  storedSession: StoredSession | null = null
  loginHandler: (username: string, password: string) => Promise<StoredSession> = async () =>
    adminSession
  verifySessionHandler: (signal?: AbortSignal) => Promise<StoredSession> = async () =>
    adminSession
  overviewHandler: (days: number, signal?: AbortSignal) => Promise<AdminOverview> = async (
    days,
  ) => makeOverview(days)
  listeningEventsHandler: (
    days: number,
    limit: number,
    offset: number,
    eventType?: string,
    search?: string,
    signal?: AbortSignal,
  ) => Promise<AdminListeningEventPage> = async (_days, limit, offset) =>
    makeListeningEventPage([], 0, limit, offset)
  recommendationStatsHandler: (
    days: number,
    signal?: AbortSignal,
  ) => Promise<RecommendationStats> = async (days) => makeRecommendationStats(days)
  recommendationSettingsHandler: (
    signal?: AbortSignal,
  ) => Promise<RecommendationSettings> = async () => makeRecommendationSettings()
  updateRecommendationSettingsHandler: (
    input: RecommendationSettingsInput,
    signal?: AbortSignal,
  ) => Promise<RecommendationSettings> = async (input) =>
    makeRecommendationSettings(input)
  downloadListeningExportHandler: (
    days: number,
    signal?: AbortSignal,
  ) => Promise<DownloadedFile> = async (days) => ({
    blob: new Blob(['event_id,event_type\n'], { type: 'text/csv' }),
    filename: `listening-${days}d.csv`,
  })
  downloadRecommendationExportHandler: (
    days: number,
    signal?: AbortSignal,
  ) => Promise<DownloadedFile> = async (days) => ({
    blob: new Blob(['shown_at,source_bucket\n'], { type: 'text/csv' }),
    filename: `recommendations-${days}d.csv`,
  })
  invitesHandler: (
    limit: number,
    offset: number,
    signal?: AbortSignal,
  ) => Promise<AdminInvitePage> = async (limit, offset) =>
    makeInvitePage([], 0, limit, offset)
  createInviteHandler: (expiresInHours: number) => Promise<AdminInvite> = async () =>
    makeInvite('INV-NEW')

  loginCalls: Array<{ username: string; password: string }> = []
  verifySessionCalls = 0
  overviewCalls: number[] = []
  listeningEventsCalls: Array<{
    days: number
    limit: number
    offset: number
    eventType: string
    search: string
  }> = []
  recommendationStatsCalls: number[] = []
  recommendationSettingsCalls = 0
  updateRecommendationSettingsCalls: RecommendationSettingsInput[] = []
  downloadListeningExportCalls: number[] = []
  downloadRecommendationExportCalls: number[] = []
  invitesCalls: Array<[number, number]> = []
  createInviteCalls: number[] = []
  logoutCalls = 0
  private listeners = new Set<() => void>()

  restoreSession(): StoredSession | null {
    return this.storedSession
  }

  async verifySession(signal?: AbortSignal): Promise<StoredSession> {
    this.verifySessionCalls += 1
    return this.verifySessionHandler(signal)
  }

  async login(username: string, password: string): Promise<StoredSession> {
    this.loginCalls.push({ username, password })
    return this.loginHandler(username, password)
  }

  logout(): void {
    this.logoutCalls += 1
    this.storedSession = null
  }

  onSessionInvalidated(listener: () => void): () => void {
    this.listeners.add(listener)
    return () => this.listeners.delete(listener)
  }

  emitInvalidated(): void {
    this.listeners.forEach((listener) => listener())
  }

  async getOverview(days: number, signal?: AbortSignal): Promise<AdminOverview> {
    this.overviewCalls.push(days)
    return this.overviewHandler(days, signal)
  }

  async getListeningEvents(
    days: number,
    limit: number,
    offset: number,
    eventType?: string,
    search?: string,
    signal?: AbortSignal,
  ): Promise<AdminListeningEventPage> {
    this.listeningEventsCalls.push({
      days,
      limit,
      offset,
      eventType: eventType ?? '',
      search: search ?? '',
    })
    return this.listeningEventsHandler(days, limit, offset, eventType, search, signal)
  }

  async downloadListeningExport(days: number, signal?: AbortSignal): Promise<DownloadedFile> {
    this.downloadListeningExportCalls.push(days)
    return this.downloadListeningExportHandler(days, signal)
  }

  async getRecommendationStats(
    days: number,
    signal?: AbortSignal,
  ): Promise<RecommendationStats> {
    this.recommendationStatsCalls.push(days)
    return this.recommendationStatsHandler(days, signal)
  }

  async getRecommendationSettings(signal?: AbortSignal): Promise<RecommendationSettings> {
    this.recommendationSettingsCalls += 1
    return this.recommendationSettingsHandler(signal)
  }

  async updateRecommendationSettings(
    input: RecommendationSettingsInput,
    signal?: AbortSignal,
  ): Promise<RecommendationSettings> {
    this.updateRecommendationSettingsCalls.push(input)
    return this.updateRecommendationSettingsHandler(input, signal)
  }

  async downloadRecommendationExport(
    days: number,
    signal?: AbortSignal,
  ): Promise<DownloadedFile> {
    this.downloadRecommendationExportCalls.push(days)
    return this.downloadRecommendationExportHandler(days, signal)
  }

  async getInvites(
    limit: number,
    offset: number,
    signal?: AbortSignal,
  ): Promise<AdminInvitePage> {
    this.invitesCalls.push([limit, offset])
    return this.invitesHandler(limit, offset, signal)
  }

  async createInvite(expiresInHours: number): Promise<AdminInvite> {
    this.createInviteCalls.push(expiresInHours)
    return this.createInviteHandler(expiresInHours)
  }
}
