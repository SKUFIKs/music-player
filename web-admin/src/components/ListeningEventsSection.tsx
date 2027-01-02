import { ListMusic, LoaderCircle, Search } from 'lucide-react'
import type { AdminListeningEvent } from '../api/types'
import { LISTENING_EVENT_TYPES } from '../lib/constants'
import {
  eventTypeLabel,
  formatNumber,
  formatTimestamp,
} from '../lib/format'
import { ErrorBanner } from './ErrorBanner'

interface ListeningEventsSectionProps {
  events: AdminListeningEvent[]
  total: number
  hasLoaded: boolean
  isLoading: boolean
  isLoadingMore: boolean
  hasMore: boolean
  error: string | null
  eventType: string
  searchInput: string
  onEventTypeChange: (value: string) => void
  onSearchInputChange: (value: string) => void
  onSearchSubmit: () => void
  onRetry: () => void
  onLoadMore: () => void
}

export function ListeningEventsSection({
  events,
  total,
  hasLoaded,
  isLoading,
  isLoadingMore,
  hasMore,
  error,
  eventType,
  searchInput,
  onEventTypeChange,
  onSearchInputChange,
  onSearchSubmit,
  onRetry,
  onLoadMore,
}: ListeningEventsSectionProps) {
  return (
    <article
      className="panel listening-events-panel"
      aria-labelledby="listening-events-title"
    >
      <header className="panel__header panel__header--row">
        <div>
          <span className="panel__eyebrow">
            <ListMusic size={15} aria-hidden="true" />
            Журнал
          </span>
          <h3 id="listening-events-title">События прослушивания</h3>
          <p>Последние действия слушателей с фильтрацией по типу и поиском.</p>
        </div>
        <span className="panel__pill" aria-live="polite">
          {formatNumber(events.length)} из {formatNumber(total)}
        </span>
      </header>

      <form
        className="events-toolbar"
        onSubmit={(submitEvent) => {
          submitEvent.preventDefault()
          onSearchSubmit()
        }}
      >
        <div className="filter-field">
          <label htmlFor="listening-event-type">Тип события</label>
          <select
            id="listening-event-type"
            value={eventType}
            onChange={(changeEvent) => onEventTypeChange(changeEvent.target.value)}
          >
            <option value="">Все события</option>
            {LISTENING_EVENT_TYPES.map((type) => (
              <option key={type} value={type}>
                {eventTypeLabel(type)}
              </option>
            ))}
          </select>
        </div>
        <div className="filter-field filter-field--grow">
          <label htmlFor="listening-event-search">Поиск</label>
          <input
            id="listening-event-search"
            type="search"
            placeholder="Пользователь, трек или артист"
            value={searchInput}
            onChange={(changeEvent) => onSearchInputChange(changeEvent.target.value)}
          />
        </div>
        <button type="submit" className="button button--secondary events-toolbar__submit">
          <Search size={16} aria-hidden="true" />
          Найти
        </button>
      </form>

      {error ? <ErrorBanner message={error} onRetry={onRetry} /> : null}

      {isLoading && events.length === 0 ? <EventsRowsSkeleton /> : null}

      {!isLoading && hasLoaded && events.length === 0 && !error ? (
        <div className="empty-state">
          <span className="empty-state__icon" aria-hidden="true">
            <Search size={24} />
          </span>
          <div>
            <strong>События не найдены</strong>
            <p>Попробуйте изменить период, тип события или поисковый запрос.</p>
          </div>
        </div>
      ) : null}

      {events.length > 0 ? (
        <>
          <div className="table-scroll">
            <table className="data-table events-table">
              <thead>
                <tr>
                  <th scope="col">Время</th>
                  <th scope="col">Пользователь</th>
                  <th scope="col">Трек</th>
                  <th scope="col">Событие</th>
                  <th scope="col">Прослушано %</th>
                </tr>
              </thead>
              <tbody>
                {events.map((event) => (
                  <tr key={event.id}>
                    <td className="nowrap-cell">{formatTimestamp(event.createdAt)}</td>
                    <td title={event.userId}>{event.username.trim() || '—'}</td>
                    <td>
                      <div className="track-cell">
                        <strong>{event.title.trim() || 'Без названия'}</strong>
                        <span>{event.artist.trim() || 'Неизвестный исполнитель'}</span>
                      </div>
                    </td>
                    <td>
                      <span className={`event-label event-tone--${event.eventType}`}>
                        {eventTypeLabel(event.eventType)}
                      </span>
                      {event.recommendationId ? (
                        <span className="event-reco" title="ID рекомендации">
                          {event.recommendationId}
                        </span>
                      ) : null}
                    </td>
                    <td>{formatNumber(event.listenPercent)}%</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {hasMore ? (
            <button
              type="button"
              className="button button--secondary button--wide"
              onClick={onLoadMore}
              disabled={isLoadingMore || isLoading}
            >
              {isLoadingMore ? (
                <>
                  <LoaderCircle className="spin" size={17} aria-hidden="true" />
                  Загружаем…
                </>
              ) : (
                'Показать ещё'
              )}
            </button>
          ) : null}
        </>
      ) : null}
    </article>
  )
}

function EventsRowsSkeleton() {
  return (
    <div className="events-skeleton" role="status" aria-label="Загрузка событий прослушивания">
      {Array.from({ length: 5 }, (_, index) => (
        <div key={index} className="events-skeleton__row">
          <div className="skeleton skeleton--line skeleton--short" />
          <div className="skeleton skeleton--line" />
        </div>
      ))}
      <span className="sr-only">Загружаем события прослушивания…</span>
    </div>
  )
}
