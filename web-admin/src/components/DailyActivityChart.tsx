import { BarChart3 } from 'lucide-react'
import type { DailyListeningStat } from '../api/types'
import {
  formatDayLabel,
  formatNumber,
  formatShortDate,
  plural,
} from '../lib/format'

interface DailyActivityChartProps {
  daily: DailyListeningStat[]
  periodFrom: string
  periodTo: string
}

export function DailyActivityChart({
  daily,
  periodFrom,
  periodTo,
}: DailyActivityChartProps) {
  const maxEvents = daily.reduce((max, day) => Math.max(max, day.events), 0)
  const totalEvents = daily.reduce((sum, day) => sum + day.events, 0)
  const lastActiveIndex = daily.reduce(
    (last, day, index) => (day.events > 0 ? index : last),
    -1,
  )
  const startDate = periodFrom || daily[0]?.date || ''
  const endDate = periodTo || daily.at(-1)?.date || ''
  const description =
    daily.length === 0
      ? 'График активности по дням: нет данных'
      : `График активности по дням: ${plural(daily.length, 'день', 'дня', 'дней')}, максимум ${maxEvents} событий в день, всего ${totalEvents} событий`

  return (
    <article className="panel chart-panel">
      <header className="panel__header">
        <div>
          <span className="panel__eyebrow">
            <BarChart3 size={15} aria-hidden="true" />
            Динамика
          </span>
          <h2>Активность по дням</h2>
          <p>Количество событий прослушивания за каждый день периода.</p>
        </div>
        {daily.length > 0 ? (
          <span className="panel__pill">Максимум: {formatNumber(maxEvents)}</span>
        ) : null}
      </header>

      {daily.length === 0 ? (
        <div className="chart-empty">Нет данных для графика</div>
      ) : (
        <>
          <div className="chart">
            <div className="chart__y-axis" aria-hidden="true">
              <span>{formatNumber(maxEvents)}</span>
              <span>{formatNumber(Math.round(maxEvents / 2))}</span>
              <span>0</span>
            </div>
            <div className="chart__plot" role="img" aria-label={description}>
              <span className="chart__gridline chart__gridline--top" aria-hidden="true" />
              <span className="chart__gridline chart__gridline--middle" aria-hidden="true" />
              <span className="chart__gridline chart__gridline--bottom" aria-hidden="true" />
              <div className="chart__bars">
                {daily.map((day, index) => {
                  const height =
                    maxEvents > 0 && day.events > 0
                      ? Math.max((day.events / maxEvents) * 100, 2)
                      : 0
                  const isCurrent = index === lastActiveIndex
                  return (
                    <div
                      key={day.date}
                      className="chart__slot"
                      title={`${formatDayLabel(day.date)}: ${formatNumber(day.events)} событий, ${formatNumber(day.activeListeners)} слушателей`}
                    >
                      {height > 0 ? (
                        <span
                          className={`chart__bar${isCurrent ? ' chart__bar--current' : ''}`}
                          style={{ height: `${height}%` }}
                          data-testid="activity-bar"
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
            <span className="chart__total">Всего: {formatNumber(totalEvents)}</span>
            <span>{formatShortDate(endDate)}</span>
          </div>
        </>
      )}
    </article>
  )
}
