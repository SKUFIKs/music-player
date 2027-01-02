import { Users } from 'lucide-react'
import type { TopArtistStat } from '../api/types'
import { formatMinutes, formatNumber } from '../lib/format'

interface TopArtistsProps {
  artists: TopArtistStat[]
}

export function TopArtists({ artists }: TopArtistsProps) {
  const visibleArtists = artists.slice(0, 10)

  return (
    <article className="panel top-artists-panel">
      <header className="panel__header">
        <div>
          <span className="panel__eyebrow">
            <Users size={15} aria-hidden="true" />
            Артисты
          </span>
          <h2>Топ артистов</h2>
          <p>Самые прослушиваемые исполнители за выбранный период.</p>
        </div>
      </header>

      {visibleArtists.length === 0 ? (
        <div className="empty-state">
          <span className="empty-state__icon" aria-hidden="true">
            <Users size={24} />
          </span>
          <div>
            <strong>Пока нет данных по артистам</strong>
            <p>Статистика появится после первых прослушиваний.</p>
          </div>
        </div>
      ) : (
        <div className="table-scroll">
          <table className="data-table top-artists-table">
            <thead>
              <tr>
                <th scope="col">#</th>
                <th scope="col">Артист</th>
                <th scope="col">События</th>
                <th scope="col">Завершено</th>
                <th scope="col">Пропуски</th>
                <th scope="col">Слушатели</th>
                <th scope="col">Время</th>
              </tr>
            </thead>
            <tbody>
              {visibleArtists.map((artist, index) => (
                <tr key={`${artist.artist}-${index}`}>
                  <td>
                    <span className={`rank-badge${index < 3 ? ' rank-badge--top' : ''}`}>
                      {index + 1}
                    </span>
                  </td>
                  <td>
                    <div className="track-cell">
                      <strong>{artist.artist.trim() || 'Неизвестный исполнитель'}</strong>
                    </div>
                  </td>
                  <td>{formatNumber(artist.events)}</td>
                  <td>{formatNumber(artist.playComplete)}</td>
                  <td>{formatNumber(artist.skips)}</td>
                  <td>{formatNumber(artist.uniqueListeners)}</td>
                  <td>{formatMinutes(artist.listeningMinutes)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </article>
  )
}
