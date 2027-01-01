import type {
  AdminApi,
  AdminClientContract,
  AdminInvite,
  AdminInvitePage,
  AdminOverview,
  StoredSession,
} from '../api/types'
import { adminSession, makeInvite, makeInvitePage, makeOverview } from './fixtures'

export class FakeAdminClient implements AdminClientContract, AdminApi {
  storedSession: StoredSession | null = null
  loginHandler: (username: string, password: string) => Promise<StoredSession> = async () =>
    adminSession
  verifySessionHandler: (signal?: AbortSignal) => Promise<StoredSession> = async () =>
    adminSession
  overviewHandler: (days: number, signal?: AbortSignal) => Promise<AdminOverview> = async (
    days,
  ) => makeOverview(days)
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
