import {
  Activity,
  CircleCheckBig,
  Download,
  Eye,
  ListMusic,
  LoaderCircle,
  SkipForward,
  ThumbsUp,
  Users,
} from 'lucide-react'
import type { RecommendationStats } from '../api/types'
import {
  formatNumber,
  formatPercent,
  periodLabel,
  recommendationBucketLabel,
  recommendationProviderLabel,
} from '../lib/format'
import { ErrorBanner } from './ErrorBanner'
import { MetricCard } from './MetricCard'
import { RecommendationDailyChart } from './RecommendationDailyChart'

interface RecommendationsSectionProps {
  stats: RecommendationStats | null
  days: number
  isLoading: boolean
  error: string | null
  isExporting: boolean
  exportError: string | null
  onRetry: () => void
  onExport: () => void
}

export function RecommendationsSection({
  stats,
  days,
  isLoading,
  error,
  isExporting,
  exportError,
  onRetry,
  onExport,
}: RecommendationsSectionProps) {
  return (
    <section
      id="recommendations"
      className="section recommendations-section"
      aria-labelledby="recommendations-title"
    >
      <div className="section-heading section-heading--toolbar">
        <div>
          <span className="section-heading__eyebrow">Качество подбора</span>
          <h2 id="recommendations-title">Рекомендации</h2>
          <p>
            Показы, реакция слушателей и эффективность источников рекомендаций за выбранный
            период.
          </p>
        </div>
        <div className="section-heading__actions">
          <span className="period-indicator">Период: {periodLabel(days)}</span>
          <button
            type="button"
            className="button button--secondary"
            onClick={onExport}
            disabled={isExporting}
            aria-busy={isExporting}
          >
            {isExporting ? (
              <LoaderCircle className="spin" size={17} aria-hidden="true" />
            ) : (
              <Download size={17} aria-hidden="true" />
            )}
            {isExporting ? 'Экспортируем…' : 'Экспорт CSV'}
          </button>
        </div>
      </div>

      {exportError ? <ErrorBanner message={exportError} /> : null}

      {stats === null ? (
        error ? (
          <ErrorBanner message={error} onRetry={onRetry} />
        ) : isLoading ? (
          <RecommendationsSkeleton />
        ) : null
      ) : (
        <>
          {error ? <ErrorBanner message={error} onRetry={onRetry} /> : null}
          <RecommendationsContent stats={stats} />
        </>
      )}
    </section>
  )
}

function RecommendationsContent({ stats }: { stats: RecommendationStats }) {
  const summary = stats.summary
  return (
    <div className="recommendations-content">
      <div className="metrics-grid recommendation-metrics-grid">
        <MetricCard
          label="Показы"
          value={formatNumber(summary.impressions)}
          hint={`за ${periodLabel(stats.period.days)}`}
          tone="violet"
          icon={<Eye size={20} />}
        />
        <MetricCard
          label="Уникальные слушатели"
          value={formatNumber(summary.uniqueUsers)}
          hint={`${formatNumber(summary.uniqueTracks)} уникальных треков`}
          tone="indigo"
          icon={<Users size={20} />}
        />
        <MetricCard
          label="Завершение %"
          value={formatPercent(summary.completionRate)}
          hint={`${formatNumber(summary.playComplete)} завершено`}
          tone="green"
          icon={<CircleCheckBig size={20} />}
        />
        <MetricCard
          label="Пропуски %"
          value={formatPercent(summary.skipRate)}
          hint={`${formatNumber(summary.skips)} пропусков`}
          tone="amber"
          icon={<SkipForward size={20} />}
        />
        <MetricCard
          label="Лайки %"
          value={formatPercent(summary.likeRate)}
          hint={`${formatNumber(summary.likes)} лайков`}
          tone="rose"
          icon={<ThumbsUp size={20} />}
        />
      </div>

      <RecommendationDailyChart daily={stats.daily} />

      <RecommendationGroupsTable stats={stats} />
      <RecommendationTopTracksTable stats={stats} />
    </div>
  )
}

function RecommendationGroupsTable({ stats }: { stats: RecommendationStats }) {
  return (
    <article className="panel recommendation-table-panel">
      <header className="panel__header panel__header--row">
        <div>
          <span className="panel__eyebrow">
            <Activity size={15} aria-hidden="true" />
            Источники
          </span>
          <h3>Эффективность по источникам</h3>
          <p>Показы и реакции в разрезе bucket-источника и graph-провайдера.</p>
        </div>
        <span className="panel__pill">{formatNumber(stats.groups.length)}</span>
      </header>

      {stats.groups.length === 0 ? (
        <div className="empty-state">
          <span className="empty-state__icon" aria-hidden="true">
            <Activity size={24} />
          </span>
          <div>
            <strong>Нет данных по источникам</strong>
            <p>Статистика появится после первых показов рекомендаций.</p>
          </div>
        </div>
      ) : (
        <div className="table-scroll">
          <table className="data-table recommendation-table">
            <thead>
              <tr>
                <th scope="col">Источник</th>
                <th scope="col">Провайдер</th>
                <th scope="col">Показы</th>
                <th scope="col">Завершено</th>
                <th scope="col">Пропуски</th>
                <th scope="col">Лайки</th>
                <th scope="col">Дизлайки</th>
                <th scope="col">Завершение %</th>
                <th scope="col">Пропуски %</th>
                <th scope="col">Лайки %</th>
              </tr>
            </thead>
            <tbody>
              {stats.groups.map((group, index) => (
                <tr key={`${group.sourceBucket}-${group.graphProvider}-${index}`}>
                  <td>
                    <span className="source-bucket" title={group.sourceBucket}>
                      {recommendationBucketLabel(group.sourceBucket)}
                    </span>
                  </td>
                  <td title={group.graphProvider}>
                    {recommendationProviderLabel(group.graphProvider)}
                  </td>
                  <td>{formatNumber(group.impressions)}</td>
                  <td>{formatNumber(group.playComplete)}</td>
                  <td>{formatNumber(group.skips)}</td>
                  <td>{formatNumber(group.likes)}</td>
                  <td>{formatNumber(group.dislikes)}</td>
                  <td>{formatPercent(group.completionRate)}</td>
                  <td>{formatPercent(group.skipRate)}</td>
                  <td>{formatPercent(group.likeRate)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </article>
  )
}

function RecommendationTopTracksTable({ stats }: { stats: RecommendationStats }) {
  return (
    <article className="panel recommendation-table-panel">
      <header className="panel__header panel__header--row">
        <div>
          <span className="panel__eyebrow">
            <ListMusic size={15} aria-hidden="true" />
            Рейтинг
          </span>
          <h3>Топ рекомендуемых треков</h3>
          <p>Треки с наибольшим числом показов и лучшей реакцией слушателей.</p>
        </div>
        <span className="panel__pill">{formatNumber(stats.topTracks.length)}</span>
      </header>

      {stats.topTracks.length === 0 ? (
        <div className="empty-state">
          <span className="empty-state__icon" aria-hidden="true">
            <ListMusic size={24} />
          </span>
          <div>
            <strong>Пока нет рекомендованных треков</strong>
            <p>Статистика появится после первых показов рекомендаций.</p>
          </div>
        </div>
      ) : (
        <div className="table-scroll">
          <table className="data-table recommendation-table">
            <thead>
              <tr>
                <th scope="col">#</th>
                <th scope="col">Трек</th>
                <th scope="col">Показы</th>
                <th scope="col">Завершено</th>
                <th scope="col">Пропуски</th>
                <th scope="col">Лайки</th>
                <th scope="col">Лайки %</th>
                <th scope="col">Средний ранг</th>
              </tr>
            </thead>
            <tbody>
              {stats.topTracks.map((track, index) => (
                <tr key={track.trackId || `${track.artist}-${track.title}-${index}`}>
                  <td>
                    <span className={`rank-badge${index < 3 ? ' rank-badge--top' : ''}`}>
                      {index + 1}
                    </span>
                  </td>
                  <td>
                    <div className="track-cell">
                      <strong>{track.title.trim() || 'Без названия'}</strong>
                      <span>{track.artist.trim() || 'Неизвестный исполнитель'}</span>
                    </div>
                  </td>
                  <td>{formatNumber(track.impressions)}</td>
                  <td>{formatNumber(track.playComplete)}</td>
                  <td>{formatNumber(track.skips)}</td>
                  <td>{formatNumber(track.likes)}</td>
                  <td>{formatPercent(track.likeRate)}</td>
                  <td>
                    {Number.isFinite(track.averageRank)
                      ? track.averageRank.toFixed(1)
                      : '—'}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </article>
  )
}

function RecommendationsSkeleton() {
  return (
    <div
      className="recommendations-content"
      role="status"
      aria-label="Загрузка статистики рекомендаций"
    >
      <div className="metrics-grid recommendation-metrics-grid">
        {Array.from({ length: 5 }, (_, index) => (
          <div key={index} className="metric-card metric-card--skeleton">
            <div className="skeleton skeleton--line skeleton--short" />
            <div className="skeleton skeleton--value" />
            <div className="skeleton skeleton--line skeleton--short" />
          </div>
        ))}
      </div>
      <div className="panel skeleton-panel">
        <div className="skeleton skeleton--line skeleton--short" />
        <div className="skeleton skeleton--chart" />
      </div>
      <div className="panel skeleton-panel">
        <div className="skeleton skeleton--line skeleton--short" />
        {Array.from({ length: 4 }, (_, index) => (
          <div key={index} className="skeleton skeleton--line" />
        ))}
      </div>
      <span className="sr-only">Загружаем статистику рекомендаций…</span>
    </div>
  )
}
