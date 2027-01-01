import {
  Activity,
  CircleCheckBig,
  Clock3,
  Headphones,
  LayoutDashboard,
  LibraryBig,
  ListMusic,
  LogOut,
  Music2,
  RefreshCw,
  Repeat2,
  SkipForward,
  ThumbsDown,
  ThumbsUp,
  Ticket,
  UserRoundPlus,
  Users,
} from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { errorMessage, isAbortError } from '../api/client'
import type {
  AdminClientContract,
  AdminInvite,
  AdminOverview,
  AdminUser,
} from '../api/types'
import {
  ADMIN_PERIOD_OPTIONS,
  INVITES_PAGE_SIZE,
} from '../lib/constants'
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
import { InvitesSection } from './InvitesSection'
import { MetricCard } from './MetricCard'
import { TopTracks } from './TopTracks'

interface DashboardProps {
  client: AdminClientContract
  user: AdminUser
  onLogout: () => void
}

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

export function Dashboard({ client, user, onLogout }: DashboardProps) {
  const [activeSection, setActiveSection] = useState<'overview' | 'invites'>('overview')

  const [days, setDays] = useState<number>(30)
  const [overviewTick, setOverviewTick] = useState(0)
  const [overview, setOverview] = useState<AdminOverview | null>(null)
  const [isOverviewLoading, setIsOverviewLoading] = useState(true)
  const [isOverviewRefreshing, setIsOverviewRefreshing] = useState(false)
  const [overviewError, setOverviewError] = useState<string | null>(null)
  const hasOverviewRef = useRef(false)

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

  function handlePeriodChange(nextDays: number) {
    if (nextDays === days) return
    hasOverviewRef.current = false
    setOverview(null)
    setIsOverviewLoading(true)
    setIsOverviewRefreshing(false)
    setOverviewError(null)
    setDays(nextDays)
  }

  function retryOverview() {
    setOverviewTick((value) => value + 1)
  }

  function retryInvites() {
    setInvitesTick((value) => value + 1)
  }

  function refreshAll() {
    setOverviewTick((value) => value + 1)
    setInvitesTick((value) => value + 1)
  }

  const isHeaderBusy = isOverviewLoading || isOverviewRefreshing || isInvitesLoading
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
        </section>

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
