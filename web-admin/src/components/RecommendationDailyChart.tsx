import { BarChart3 } from 'lucide-react'
import type { RecommendationDailyStat } from '../api/types'
import {
  formatDayLabel,
  formatNumber,
  formatShortDate,
  plural,
} from '../lib/format'

interface RecommendationDailyChartProps {
  daily: RecommendationDailyStat[]
}

export function RecommendationDailyChart({ daily }: RecommendationDailyChartProps) {
  const maxImpressions = daily.reduce((max, day) => Math.max(max, day.impressions), 0)
  const totalImpressions = daily.reduce((sum, day) => sum + day.impressions, 0)
  const startDate = daily[0]?.date ?? ''
  const endDate = daily.at(-1)?.date ?? ''
  const description =
    daily.length === 0
      ? 'График показов рекомендаций по дням: нет данных'
      : `График показов рекомендаций по дням: ${plural(daily.length, 'день', 'дня', 'дней')}, максимум ${formatNumber(maxImpressions)} показов в день, всего ${formatNumber(totalImpressions)} показов`

  return (
    <article className="panel chart-panel recommendation-daily-panel">
      <header className="panel__header">
        <div>
          <span className="panel__eyebrow">
            <BarChart3 size={15} aria-hidden="true" />
            Динамика
          </span>
          <h2>Показы по дням</h2>
          <p>Количество показов рекомендаций за каждый день периода.</p>
        </div>
        {daily.length > 0 ? (
          <span className="panel__pill">Максимум: {formatNumber(maxImpressions)}</span>
        ) : null}
      </header>

      {daily.length === 0 ? (
        <div className="chart-empty">Нет данных для графика</div>
      ) : (
        <>
          <div className="chart">
            <div className="chart__y-axis" aria-hidden="true">
              <span>{formatNumber(maxImpressions)}</span>
              <span>{formatNumber(Math.round(maxImpressions / 2))}</span>
              <span>0</span>
            </div>
            <div className="chart__plot" role="img" aria-label={description}>
              <span className="chart__gridline chart__gridline--top" aria-hidden="true" />
              <span className="chart__gridline chart__gridline--middle" aria-hidden="true" />
              <span className="chart__gridline chart__gridline--bottom" aria-hidden="true" />
              <div className="chart__bars">
                {daily.map((day) => {
                  const height =
                    maxImpressions > 0 && day.impressions > 0
                      ? Math.max((day.impressions / maxImpressions) * 100, 2)
                      : 0
                  return (
                    <div
                      key={day.date}
                      className="chart__slot"
                      title={`${formatDayLabel(day.date)}: ${formatNumber(day.impressions)} показов, ${formatNumber(day.playComplete)} завершено, ${formatNumber(day.skips)} пропусков`}
                    >
                      {height > 0 ? (
                        <span
                          className="chart__bar chart__bar--reco"
                          style={{ height: `${height}%` }}
                          data-testid="recommendation-daily-bar"
                        />
                      ) : null}
                    </div>
                  )
                })}
              </div>
            </div>
          </div>
          <div className="chart__x-axis">
            <span>{formatShortDate(startDate)}</span>
            <span className="chart__total">Всего: {formatNumber(totalImpressions)}</span>
            <span>{formatShortDate(endDate)}</span>
          </div>
        </>
      )}
    </article>
  )
}
