import { PieChart } from 'lucide-react'
import type { ListeningEventTypeStat } from '../api/types'
import { eventTypeLabel, formatPercent } from '../lib/format'

interface EventBreakdownProps {
  eventTypes: ListeningEventTypeStat[]
}

export function EventBreakdown({ eventTypes }: EventBreakdownProps) {
  return (
    <article className="panel breakdown-panel">
      <header className="panel__header">
        <div>
          <span className="panel__eyebrow">
            <PieChart size={15} aria-hidden="true" />
            Структура
          </span>
          <h2>Распределение событий</h2>
          <p>Доля каждого типа действий в общем потоке.</p>
        </div>
      </header>

      {eventTypes.length === 0 ? (
        <div className="chart-empty">Событий пока нет</div>
      ) : (
        <ul className="breakdown-list">
          {eventTypes.map((stat) => {
            const share = Number.isFinite(stat.share)
              ? Math.min(1, Math.max(0, stat.share))
              : 0
            return (
              <li key={stat.eventType} className="breakdown-item">
                <div className="breakdown-item__row">
                  <span className={`breakdown-item__name event-tone--${stat.eventType}`}>
                    <span className="breakdown-item__dot" aria-hidden="true" />
                    {eventTypeLabel(stat.eventType)}
                  </span>
                  <span className="breakdown-item__value">
                    {stat.count} · {formatPercent(share)}
                  </span>
                </div>
                <div className="progress-track" aria-hidden="true">
                  <span
                    className={`progress-track__fill event-bg--${stat.eventType}`}
                    style={{ width: `${share * 100}%` }}
                  />
                </div>
              </li>
            )
          })}
        </ul>
      )}
    </article>
  )
}
