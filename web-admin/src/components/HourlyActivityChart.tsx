import { Clock3 } from 'lucide-react'
import type { HourlyListeningStat } from '../api/types'
import { formatNumber } from '../lib/format'

interface HourlyActivityChartProps {
  hourly: HourlyListeningStat[]
}

export function HourlyActivityChart({ hourly }: HourlyActivityChartProps) {
  const byHour = new Map<number, HourlyListeningStat>()
  for (const item of hourly) {
    if (Number.isInteger(item.hour) && item.hour >= 0 && item.hour < 24) {
      byHour.set(item.hour, item)
    }
  }

  const slots = Array.from({ length: 24 }, (_, hour) => {
    const item = byHour.get(hour)
    return {
      hour,
      events: item?.events ?? 0,
      activeListeners: item?.activeListeners ?? 0,
      listeningMinutes: item?.listeningMinutes ?? 0,
    }
  })
  const maxEvents = slots.reduce((max, slot) => Math.max(max, slot.events), 0)
  const totalEvents = slots.reduce((sum, slot) => sum + slot.events, 0)
  const description = `График активности по часам: 24 часа, максимум ${formatNumber(maxEvents)} событий в час, всего ${formatNumber(totalEvents)} событий`

  return (
    <article className="panel hourly-panel">
      <header className="panel__header">
        <div>
          <span className="panel__eyebrow">
            <Clock3 size={15} aria-hidden="true" />
            По часам
          </span>
          <h2>Активность по часам</h2>
          <p>Распределение событий прослушивания по часам суток (UTC).</p>
        </div>
        {hourly.length > 0 ? (
          <span className="panel__pill">Пик: {formatNumber(maxEvents)}</span>
        ) : null}
      </header>

      {hourly.length === 0 ? (
        <div className="chart-empty hourly-chart__empty">Нет данных для графика</div>
      ) : (
        <div className="hourly-chart" role="img" aria-label={description}>
          <div className="hourly-chart__plot">
            <div className="hourly-chart__bars">
              {slots.map((slot) => {
                const hourLabel = String(slot.hour).padStart(2, '0')
                const height =
                  maxEvents > 0 && slot.events > 0
                    ? Math.max((slot.events / maxEvents) * 100, 4)
                    : 0
                return (
                  <div
                    key={slot.hour}
                    className="hourly-chart__slot"
                    title={`${hourLabel}:00 — ${formatNumber(slot.events)} событий, ${formatNumber(slot.activeListeners)} слушателей, ${formatNumber(Math.round(slot.listeningMinutes))} мин`}
                  >
                    <span
                      className={`hourly-chart__bar${slot.events === 0 ? ' hourly-chart__bar--empty' : ''}`}
                      style={{ height: slot.events === 0 ? '2px' : `${height}%` }}
                      data-testid="hourly-bar"
                    />
                  </div>
                )
              })}
            </div>
          </div>
          <div className="hourly-chart__labels" aria-hidden="true">
            {slots.map((slot) => (
              <span key={slot.hour}>{String(slot.hour).padStart(2, '0')}</span>
            ))}
          </div>
        </div>
      )}
    </article>
  )
}
