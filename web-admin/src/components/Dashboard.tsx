import {
  Activity,
  CircleCheckBig,
  Clock3,
  Download,
  Headphones,
  LayoutDashboard,
  LibraryBig,
  ListMusic,
  LoaderCircle,
  LogOut,
  Music2,
  RefreshCw,
  Repeat2,
  SkipForward,
  SlidersHorizontal,
  Sparkles,
  ThumbsDown,
  ThumbsUp,
  Ticket,
  UserRoundPlus,
  Users,
} from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { errorMessage, isAbortError } from '../api/client'
import type {
  AdminListeningEvent,
  AdminClientContract,
  AdminInvite,
  AdminOverview,
  AdminUser,
  RecommendationSettings,
  RecommendationStats,
} from '../api/types'
import {
  ADMIN_PERIOD_OPTIONS,
  INVITES_PAGE_SIZE,
  LISTENING_EVENTS_PAGE_SIZE,
} from '../lib/constants'
import { triggerBlobDownload } from '../lib/download'
import {
  formatMinutes,
  formatNumber,
  formatPercent,
  formatTimestamp,
  periodLabel,
  plural,
} from '../lib/format'
import { DailyActivityChart } from './DailyActivityChart'
import { ErrorBanner } from './ErrorBanner'
import { EventBreakdown } from './EventBreakdown'
import { HourlyActivityChart } from './HourlyActivityChart'
import { InvitesSection } from './InvitesSection'
import { ListeningEventsSection } from './ListeningEventsSection'
import { MetricCard } from './MetricCard'
import { RecommendationSettingsSection } from './RecommendationSettingsSection'
import { RecommendationsSection } from './RecommendationsSection'
import { TopArtists } from './TopArtists'
import { TopTracks } from './TopTracks'

interface DashboardProps {
  client: AdminClientContract
  user: AdminUser
  onLogout: () => void
}

type ActiveSection = 'overview' | 'recommendations' | 'settings' | 'invites'

function mergeInvites(existing: AdminInvite[], incoming: AdminInvite[]): AdminInvite[] {
  const seen = new Set(existing.map((item) => item.code))
  const merged = [...existing]
  for (const item of incoming) {
    if (!seen.has(item.code)) {
      seen.add(item.code)
      merged.push(item)
    }
  }
  return merged
}

function mergeListeningEvents(
  existing: AdminListeningEvent[],
  incoming: AdminListeningEvent[],
): AdminListeningEvent[] {
  const seen = new Set(existing.map((item) => item.id))
  const merged = [...existing]
  for (const item of incoming) {
    if (!seen.has(item.id)) {
      seen.add(item.id)
      merged.push(item)
    }
  }
  return merged
}

export function Dashboard({ client, user, onLogout }: DashboardProps) {
  const [activeSection, setActiveSection] = useState<ActiveSection>('overview')

  const [days, setDays] = useState<number>(30)
  const [overviewTick, setOverviewTick] = useState(0)
  const [overview, setOverview] = useState<AdminOverview | null>(null)
  const [isOverviewLoading, setIsOverviewLoading] = useState(true)
  const [isOverviewRefreshing, setIsOverviewRefreshing] = useState(false)
  const [overviewError, setOverviewError] = useState<string | null>(null)
  const [isOverviewExporting, setIsOverviewExporting] = useState(false)
  const [overviewExportError, setOverviewExportError] = useState<string | null>(null)
  const hasOverviewRef = useRef(false)

  const [recommendationsTick, setRecommendationsTick] = useState(0)
  const [recommendationStats, setRecommendationStats] = useState<RecommendationStats | null>(
    null,
  )
  const [isRecommendationsLoading, setIsRecommendationsLoading] = useState(true)
  const [isRecommendationsRefreshing, setIsRecommendationsRefreshing] = useState(false)
  const [recommendationsError, setRecommendationsError] = useState<string | null>(null)
  const [isRecommendationsExporting, setIsRecommendationsExporting] = useState(false)
  const [recommendationsExportError, setRecommendationsExportError] = useState<string | null>(
    null,
  )
  const hasRecommendationsRef = useRef(false)

  const [eventsTick, setEventsTick] = useState(0)
  const [events, setEvents] = useState<AdminListeningEvent[]>([])
  const [eventsTotal, setEventsTotal] = useState(0)
  const [eventsOffset, setEventsOffset] = useState(0)
  const [hasLoadedEvents, setHasLoadedEvents] = useState(false)
  const [isEventsLoading, setIsEventsLoading] = useState(true)
  const [isLoadingMoreEvents, setIsLoadingMoreEvents] = useState(false)
  const [eventsError, setEventsError] = useState<string | null>(null)
  const [eventTypeFilter, setEventTypeFilter] = useState('')
  const [eventSearchInput, setEventSearchInput] = useState('')
  const [eventSearchFilter, setEventSearchFilter] = useState('')
  const eventsGenerationRef = useRef(0)

  const [settingsTick, setSettingsTick] = useState(0)
  const [recommendationSettings, setRecommendationSettings] =
    useState<RecommendationSettings | null>(null)
  const [isSettingsLoading, setIsSettingsLoading] = useState(true)
  const [isSettingsRefreshing, setIsSettingsRefreshing] = useState(false)
  const [settingsError, setSettingsError] = useState<string | null>(null)
  const hasSettingsRef = useRef(false)

  const [invitesTick, setInvitesTick] = useState(0)
  const [invites, setInvites] = useState<AdminInvite[]>([])
  const [invitesTotal, setInvitesTotal] = useState(0)
  const [invitesOffset, setInvitesOffset] = useState(0)
  const [hasLoadedInvites, setHasLoadedInvites] = useState(false)
  const [isInvitesLoading, setIsInvitesLoading] = useState(true)
  const [isLoadingMoreInvites, setIsLoadingMoreInvites] = useState(false)
  const [invitesError, setInvitesError] = useState<string | null>(null)
  const invitesGenerationRef = useRef(0)

  useEffect(() => {
    const controller = new AbortController()
    if (hasOverviewRef.current) {
      setIsOverviewRefreshing(true)
    } else {
      setIsOverviewLoading(true)
    }
    setOverviewError(null)

    client
      .getOverview(days, controller.signal)
      .then((data) => {
        if (controller.signal.aborted) return
        hasOverviewRef.current = true
        setOverview(data)
        setOverviewError(null)
      })
      .catch((caught: unknown) => {
        if (controller.signal.aborted || isAbortError(caught)) return
        setOverviewError(errorMessage(caught, 'Не удалось загрузить статистику.'))
      })
      .finally(() => {
        if (controller.signal.aborted) return
        setIsOverviewLoading(false)
        setIsOverviewRefreshing(false)
      })

    return () => controller.abort()
  }, [client, days, overviewTick])

  useEffect(() => {
    const controller = new AbortController()
    if (hasRecommendationsRef.current) {
      setIsRecommendationsRefreshing(true)
    } else {
      setIsRecommendationsLoading(true)
    }
    setRecommendationsError(null)

    client
      .getRecommendationStats(days, controller.signal)
      .then((data) => {
        if (controller.signal.aborted) return
        hasRecommendationsRef.current = true
        setRecommendationStats(data)
        setRecommendationsError(null)
      })
      .catch((caught: unknown) => {
        if (controller.signal.aborted || isAbortError(caught)) return
        setRecommendationsError(
          errorMessage(caught, 'Не удалось загрузить статистику рекомендаций.'),
        )
      })
      .finally(() => {
        if (controller.signal.aborted) return
        setIsRecommendationsLoading(false)
        setIsRecommendationsRefreshing(false)
      })

    return () => controller.abort()
  }, [client, days, recommendationsTick])

  useEffect(() => {
    const generation = ++eventsGenerationRef.current
    const controller = new AbortController()
    setIsEventsLoading(true)
    setIsLoadingMoreEvents(false)
    setEventsError(null)

    client
      .getListeningEvents(
        days,
        LISTENING_EVENTS_PAGE_SIZE,
        0,
        eventTypeFilter,
        eventSearchFilter,
        controller.signal,
      )
      .then((page) => {
        if (controller.signal.aborted || generation !== eventsGenerationRef.current) return
        setEvents(page.items)
        setEventsTotal(Math.max(0, page.total))
        setEventsOffset(Math.min(page.items.length, Math.max(0, page.total)))
        setHasLoadedEvents(true)
        setEventsError(null)
      })
      .catch((caught: unknown) => {
        if (
          controller.signal.aborted ||
          isAbortError(caught) ||
          generation !== eventsGenerationRef.current
        ) {
          return
        }
        setEventsError(errorMessage(caught, 'Не удалось загрузить события прослушивания.'))
      })
      .finally(() => {
        if (generation !== eventsGenerationRef.current) return
        setIsEventsLoading(false)
      })

    return () => controller.abort()
  }, [client, days, eventsTick, eventTypeFilter, eventSearchFilter])

  useEffect(() => {
    const controller = new AbortController()
    if (hasSettingsRef.current) {
      setIsSettingsRefreshing(true)
    } else {
      setIsSettingsLoading(true)
    }
    setSettingsError(null)

    client
      .getRecommendationSettings(controller.signal)
      .then((data) => {
        if (controller.signal.aborted) return
        hasSettingsRef.current = true
        setRecommendationSettings(data)
        setSettingsError(null)
      })
      .catch((caught: unknown) => {
        if (controller.signal.aborted || isAbortError(caught)) return
        setSettingsError(errorMessage(caught, 'Не удалось загрузить настройки рекомендаций.'))
      })
      .finally(() => {
        if (controller.signal.aborted) return
        setIsSettingsLoading(false)
        setIsSettingsRefreshing(false)
      })

    return () => controller.abort()
  }, [client, settingsTick])

  useEffect(() => {
    const generation = ++invitesGenerationRef.current
    const controller = new AbortController()
    setIsInvitesLoading(true)
    setIsLoadingMoreInvites(false)
    setInvitesError(null)

    client
      .getInvites(INVITES_PAGE_SIZE, 0, controller.signal)
      .then((page) => {
        if (controller.signal.aborted || generation !== invitesGenerationRef.current) return
        setInvites(mergeInvites([], page.items))
        setInvitesTotal(Math.max(0, page.total))
        setInvitesOffset(Math.min(page.items.length, Math.max(0, page.total)))
        setHasLoadedInvites(true)
        setInvitesError(null)
      })
      .catch((caught: unknown) => {
        if (
          controller.signal.aborted ||
          isAbortError(caught) ||
          generation !== invitesGenerationRef.current
        ) {
          return
        }
        setInvitesError(errorMessage(caught, 'Не удалось загрузить приглашения.'))
      })
      .finally(() => {
        if (generation !== invitesGenerationRef.current) return
        setIsInvitesLoading(false)
      })

    return () => controller.abort()
  }, [client, invitesTick])

  async function loadMoreEvents() {
    if (
      isEventsLoading ||
      isLoadingMoreEvents ||
      !hasLoadedEvents ||
      eventsOffset >= eventsTotal
    ) {
      return
    }

    const generation = eventsGenerationRef.current
    const offset = eventsOffset
    setIsLoadingMoreEvents(true)
    setEventsError(null)
    try {
      const page = await client.getListeningEvents(
        days,
        LISTENING_EVENTS_PAGE_SIZE,
        offset,
        eventTypeFilter,
        eventSearchFilter,
      )
      if (generation !== eventsGenerationRef.current) return
      setEvents((current) => mergeListeningEvents(current, page.items))
      setEventsTotal(Math.max(0, page.total))
      setEventsOffset(Math.min(offset + page.items.length, Math.max(0, page.total)))
    } catch (caught) {
      if (generation !== eventsGenerationRef.current || isAbortError(caught)) return
      setEventsError(errorMessage(caught, 'Не удалось загрузить события прослушивания.'))
    } finally {
      if (generation === eventsGenerationRef.current) {
        setIsLoadingMoreEvents(false)
      }
    }
  }

  async function loadMoreInvites() {
    if (
      isInvitesLoading ||
      isLoadingMoreInvites ||
      !hasLoadedInvites ||
      invitesOffset >= invitesTotal
    ) {
      return
    }

    const generation = invitesGenerationRef.current
    const offset = invitesOffset
    setIsLoadingMoreInvites(true)
    setInvitesError(null)
    try {
      const page = await client.getInvites(INVITES_PAGE_SIZE, offset)
      if (generation !== invitesGenerationRef.current) return
      setInvites((current) => mergeInvites(current, page.items))
      setInvitesTotal(Math.max(0, page.total))
      setInvitesOffset(Math.min(offset + page.items.length, Math.max(0, page.total)))
    } catch (caught) {
      if (generation !== invitesGenerationRef.current) return
      setInvitesError(errorMessage(caught, 'Не удалось загрузить приглашения.'))
    } finally {
      if (generation === invitesGenerationRef.current) {
        setIsLoadingMoreInvites(false)
      }
    }
  }

  function resetEventsState() {
    eventsGenerationRef.current += 1
    setEvents([])
    setEventsTotal(0)
    setEventsOffset(0)
    setHasLoadedEvents(false)
    setIsLoadingMoreEvents(false)
    setEventsError(null)
    setIsEventsLoading(true)
  }

  function handleEventTypeChange(nextType: string) {
    if (nextType === eventTypeFilter) return
    resetEventsState()
    setEventTypeFilter(nextType)
  }

  function handleEventSearchSubmit() {
    const nextSearch = eventSearchInput.trim()
    resetEventsState()
    if (nextSearch === eventSearchFilter) {
      setEventsTick((value) => value + 1)
    } else {
      setEventSearchFilter(nextSearch)
    }
  }

  function handlePeriodChange(nextDays: number) {
    if (nextDays === days) return
    hasOverviewRef.current = false
    setOverview(null)
    setIsOverviewLoading(true)
    setIsOverviewRefreshing(false)
    setOverviewError(null)
    hasRecommendationsRef.current = false
    setRecommendationStats(null)
    setIsRecommendationsLoading(true)
    setIsRecommendationsRefreshing(false)
    setRecommendationsError(null)
    resetEventsState()
    setDays(nextDays)
  }

  async function handleOverviewExport() {
    if (isOverviewExporting) return
    setIsOverviewExporting(true)
    setOverviewExportError(null)
    try {
      const file = await client.downloadListeningExport(days)
      triggerBlobDownload(file.blob, file.filename)
    } catch (caught) {
      if (isAbortError(caught)) return
      setOverviewExportError(
        errorMessage(caught, 'Не удалось экспортировать статистику прослушиваний.'),
      )
    } finally {
      setIsOverviewExporting(false)
    }
  }

  async function handleRecommendationsExport() {
    if (isRecommendationsExporting) return
    setIsRecommendationsExporting(true)
    setRecommendationsExportError(null)
    try {
      const file = await client.downloadRecommendationExport(days)
      triggerBlobDownload(file.blob, file.filename)
    } catch (caught) {
      if (isAbortError(caught)) return
      setRecommendationsExportError(
        errorMessage(caught, 'Не удалось экспортировать статистику рекомендаций.'),
      )
    } finally {
      setIsRecommendationsExporting(false)
    }
  }

  function handleSettingsSaved(updated: RecommendationSettings) {
    hasSettingsRef.current = true
    setRecommendationSettings(updated)
    setSettingsError(null)
  }

  function retryOverview() {
    setOverviewTick((value) => value + 1)
  }

  function retryRecommendations() {
    setRecommendationsTick((value) => value + 1)
  }

  function retryEvents() {
    setEventsTick((value) => value + 1)
  }

  function retrySettings() {
    setSettingsTick((value) => value + 1)
  }

  function retryInvites() {
    setInvitesTick((value) => value + 1)
  }

  function refreshAll() {
    setOverviewTick((value) => value + 1)
    setRecommendationsTick((value) => value + 1)
    setEventsTick((value) => value + 1)
    setSettingsTick((value) => value + 1)
    setInvitesTick((value) => value + 1)
  }

  const isHeaderBusy =
    isOverviewLoading ||
    isOverviewRefreshing ||
    isRecommendationsLoading ||
    isRecommendationsRefreshing ||
    isEventsLoading ||
    isLoadingMoreEvents ||
    isSettingsLoading ||
    isSettingsRefreshing ||
    isInvitesLoading ||
    isLoadingMoreInvites
  const hasMoreEvents = hasLoadedEvents && eventsOffset < eventsTotal
  const hasMoreInvites = hasLoadedInvites && invitesOffset < invitesTotal
  const initial = (user.username.trim().charAt(0) || 'A').toUpperCase()

  return (
    <div className="app-shell">
      <aside className="sidebar">
        <div className="brand">
          <span className="brand__mark" aria-hidden="true">
            <Music2 size={21} />
          </span>
          <span className="brand__text">
            <span className="brand__name">Music Player</span>
            <span className="brand__caption">Admin Panel</span>
          </span>
        </div>

        <nav className="sidebar__nav" aria-label="Разделы админ-панели">
          <span className="sidebar__label">Навигация</span>
          <a
            href="#overview"
            className={`sidebar__link${activeSection === 'overview' ? ' sidebar__link--active' : ''}`}
            onClick={() => setActiveSection('overview')}
          >
            <LayoutDashboard size={18} aria-hidden="true" />
            Обзор
          </a>
          <a
            href="#recommendations"
            className={`sidebar__link${activeSection === 'recommendations' ? ' sidebar__link--active' : ''}`}
            onClick={() => setActiveSection('recommendations')}
          >
            <Sparkles size={18} aria-hidden="true" />
            Рекомендации
          </a>
          <a
            href="#settings"
            className={`sidebar__link${activeSection === 'settings' ? ' sidebar__link--active' : ''}`}
            onClick={() => setActiveSection('settings')}
          >
            <SlidersHorizontal size={18} aria-hidden="true" />
            Настройки рекомендаций
          </a>
          <a
            href="#invites"
            className={`sidebar__link${activeSection === 'invites' ? ' sidebar__link--active' : ''}`}
            onClick={() => setActiveSection('invites')}
          >
            <Ticket size={18} aria-hidden="true" />
            Приглашения
          </a>
        </nav>

        <div className="sidebar__status">
          <span className="status-dot" aria-hidden="true" />
          Защищённая сессия
        </div>

        <div className="sidebar__account">
          <div className="sidebar__avatar" aria-hidden="true">
            {initial}
          </div>
          <div className="sidebar__identity">
            <strong>{user.username}</strong>
            <span>Администратор</span>
          </div>
          <button
            type="button"
            className="icon-button icon-button--on-dark"
            onClick={onLogout}
            aria-label="Выйти из аккаунта"
            title="Выйти"
          >
            <LogOut size={18} aria-hidden="true" />
          </button>
        </div>
      </aside>

      <main className="main-content">
        <header className="page-header">
          <div>
            <span className="page-header__eyebrow">Music Player Admin</span>
            <h1>Мониторинг сервиса</h1>
            <p>Прослушивания, поведение пользователей и управление доступом.</p>
          </div>
          <div className="page-header__actions">
            {overview ? (
              <span className="updated-at">
                <Clock3 size={14} aria-hidden="true" />
                Обновлено {formatTimestamp(overview.generatedAt)}
              </span>
            ) : null}
            <button
              type="button"
              className="button button--secondary"
              onClick={refreshAll}
              disabled={isHeaderBusy}
            >
              <RefreshCw
                size={17}
                className={isHeaderBusy ? 'spin' : undefined}
                aria-hidden="true"
              />
              {isHeaderBusy ? 'Обновляем…' : 'Обновить'}
            </button>
          </div>
        </header>

        <section id="overview" className="section" aria-labelledby="overview-title">
          <div className="section-heading section-heading--toolbar">
            <div>
              <span className="section-heading__eyebrow">Аналитика</span>
              <h2 id="overview-title">Обзор прослушиваний</h2>
              <p>Ключевые метрики за выбранный период.</p>
            </div>
            <div className="section-heading__actions">
              <button
                type="button"
                className="button button--secondary"
                onClick={handleOverviewExport}
                disabled={isOverviewExporting}
                aria-busy={isOverviewExporting}
              >
                {isOverviewExporting ? (
                  <LoaderCircle className="spin" size={17} aria-hidden="true" />
                ) : (
                  <Download size={17} aria-hidden="true" />
                )}
                {isOverviewExporting ? 'Экспортируем…' : 'Экспорт CSV'}
              </button>
              <div className="period-switch" role="group" aria-label="Период аналитики">
                {ADMIN_PERIOD_OPTIONS.map((option) => (
                  <button
                    key={option}
                    type="button"
                    className={`period-switch__button${days === option ? ' period-switch__button--active' : ''}`}
                    aria-pressed={days === option}
                    onClick={() => handlePeriodChange(option)}
                  >
                    {periodLabel(option)}
                  </button>
                ))}
              </div>
            </div>
          </div>

          {overviewExportError ? <ErrorBanner message={overviewExportError} /> : null}

          {overview === null ? (
            overviewError ? (
              <ErrorBanner message={overviewError} onRetry={retryOverview} />
            ) : (
              <OverviewSkeleton />
            )
          ) : (
            <>
              {overviewError ? <ErrorBanner message={overviewError} onRetry={retryOverview} /> : null}
              <OverviewContent overview={overview} />
            </>
          )}

          <ListeningEventsSection
            events={events}
            total={eventsTotal}
            hasLoaded={hasLoadedEvents}
            isLoading={isEventsLoading}
            isLoadingMore={isLoadingMoreEvents}
            hasMore={hasMoreEvents}
            error={eventsError}
            eventType={eventTypeFilter}
            searchInput={eventSearchInput}
            onEventTypeChange={handleEventTypeChange}
            onSearchInputChange={setEventSearchInput}
            onSearchSubmit={handleEventSearchSubmit}
            onRetry={retryEvents}
            onLoadMore={loadMoreEvents}
          />
        </section>

        <RecommendationsSection
          stats={recommendationStats}
          days={days}
          isLoading={isRecommendationsLoading}
          error={recommendationsError}
          isExporting={isRecommendationsExporting}
          exportError={recommendationsExportError}
          onRetry={retryRecommendations}
          onExport={handleRecommendationsExport}
        />

        <RecommendationSettingsSection
          client={client}
          settings={recommendationSettings}
          isLoading={isSettingsLoading || isSettingsRefreshing}
          error={settingsError}
          onRetry={retrySettings}
          onSaved={handleSettingsSaved}
        />

        <InvitesSection
          client={client}
          invites={invites}
          total={invitesTotal}
          hasLoaded={hasLoadedInvites}
          isLoading={isInvitesLoading}
          isLoadingMore={isLoadingMoreInvites}
          hasMore={hasMoreInvites}
          error={invitesError}
          onRetry={retryInvites}
          onLoadMore={loadMoreInvites}
          onInviteCreated={retryInvites}
        />
      </main>
    </div>
  )
}

function OverviewContent({ overview }: { overview: AdminOverview }) {
  const summary = overview.summary
  return (
    <div className="overview-content">
      {summary.totalEvents === 0 ? (
        <div className="info-banner" role="status">
          <Activity size={18} aria-hidden="true" />
          <span>За выбранный период событий прослушивания пока нет.</span>
        </div>
      ) : null}

      <div className="metrics-grid">
        <MetricCard
          label="Активные слушатели"
          value={formatNumber(summary.activeListeners)}
          hint="слушали за период"
          tone="violet"
          icon={<Headphones size={20} />}
        />
        <MetricCard
          label="События"
          value={formatNumber(summary.totalEvents)}
          hint="всего за период"
          tone="slate"
          icon={<Activity size={20} />}
        />
        <MetricCard
          label="Завершено"
          value={formatNumber(summary.playComplete)}
          hint={`доля ${formatPercent(summary.completionRate)}`}
          tone="green"
          icon={<CircleCheckBig size={20} />}
        />
        <MetricCard
          label="Пропуски"
          value={formatNumber(summary.skips)}
          hint={`доля ${formatPercent(summary.skipRate)}`}
          tone="amber"
          icon={<SkipForward size={20} />}
        />
        <MetricCard
          label="Время прослушивания"
          value={formatMinutes(summary.listeningMinutes)}
          hint="оценочно по событиям"
          tone="blue"
          icon={<Clock3 size={20} />}
        />
        <MetricCard
          label="Повторы"
          value={formatNumber(summary.repeats)}
          hint="повторных запусков"
          tone="teal"
          icon={<Repeat2 size={20} />}
        />
        <MetricCard
          label="Новые пользователи"
          value={formatNumber(summary.newUsers)}
          hint="зарегистрировались"
          tone="indigo"
          icon={<UserRoundPlus size={20} />}
        />
        <MetricCard
          label="Всего пользователей"
          value={formatNumber(summary.totalUsers)}
          hint="в сервисе"
          tone="rose"
          icon={<Users size={20} />}
        />
      </div>

      <div className="catalog-strip">
        <div className="catalog-strip__item">
          <span className="catalog-strip__icon catalog-strip__icon--violet" aria-hidden="true">
            <LibraryBig size={18} />
          </span>
          <span>Треков в каталоге</span>
          <strong>{formatNumber(summary.totalTracks)}</strong>
        </div>
        <div className="catalog-strip__item">
          <span className="catalog-strip__icon catalog-strip__icon--teal" aria-hidden="true">
            <ListMusic size={18} />
          </span>
          <span>Плейлистов</span>
          <strong>{formatNumber(summary.totalPlaylists)}</strong>
        </div>
        <div className="catalog-strip__item">
          <span className="catalog-strip__icon catalog-strip__icon--green" aria-hidden="true">
            <ThumbsUp size={18} />
          </span>
          <span>Лайков за период</span>
          <strong>{formatNumber(summary.likes)}</strong>
        </div>
        <div className="catalog-strip__item">
          <span className="catalog-strip__icon catalog-strip__icon--rose" aria-hidden="true">
            <ThumbsDown size={18} />
          </span>
          <span>Дизлайков за период</span>
          <strong>{formatNumber(summary.dislikes)}</strong>
        </div>
        <div className="catalog-strip__summary">
          {plural(summary.totalTracks, 'трек', 'трека', 'треков')} ·{' '}
          {plural(summary.totalPlaylists, 'плейлист', 'плейлиста', 'плейлистов')}
        </div>
      </div>

      <div className="analytics-grid">
        <DailyActivityChart
          daily={overview.daily}
          periodFrom={overview.period.from}
          periodTo={overview.period.to}
        />
        <EventBreakdown eventTypes={overview.eventTypes} />
      </div>

      <HourlyActivityChart hourly={overview.hourly} />
      <TopArtists artists={overview.topArtists} />
      <TopTracks tracks={overview.topTracks} />
    </div>
  )
}

function OverviewSkeleton() {
  return (
    <div className="overview-content" role="status" aria-label="Загрузка статистики">
      <div className="metrics-grid">
        {Array.from({ length: 8 }, (_, index) => (
          <div key={index} className="metric-card metric-card--skeleton">
            <div className="skeleton skeleton--line skeleton--short" />
            <div className="skeleton skeleton--value" />
            <div className="skeleton skeleton--line skeleton--short" />
          </div>
        ))}
      </div>
      <div className="analytics-grid">
        <div className="panel skeleton-panel">
          <div className="skeleton skeleton--line skeleton--short" />
          <div className="skeleton skeleton--chart" />
        </div>
        <div className="panel skeleton-panel">
          <div className="skeleton skeleton--line skeleton--short" />
          {Array.from({ length: 5 }, (_, index) => (
            <div key={index} className="skeleton skeleton--line" />
          ))}
        </div>
      </div>
      <span className="sr-only">Загружаем статистику…</span>
    </div>
  )
}
