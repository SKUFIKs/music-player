import { ListMusic } from 'lucide-react'
import type { TopTrackStat } from '../api/types'
import { formatMinutes, formatNumber, plural } from '../lib/format'

interface TopTracksProps {
  tracks: TopTrackStat[]
}

export function TopTracks({ tracks }: TopTracksProps) {
  const visibleTracks = tracks.slice(0, 10)

  return (
    <article className="panel tracks-panel">
      <header className="panel__header">
        <div>
          <span className="panel__eyebrow">
            <ListMusic size={15} aria-hidden="true" />
            Рейтинг
          </span>
          <h2>Топ треков</h2>
          <p>Самые прослушиваемые композиции за выбранный период.</p>
        </div>
      </header>

      {visibleTracks.length === 0 ? (
        <div className="empty-state">
          <span className="empty-state__icon" aria-hidden="true">
            <ListMusic size={24} />
          </span>
          <div>
            <strong>Пока нет прослушанных треков</strong>
            <p>Статистика появится после первых событий прослушивания.</p>
          </div>
        </div>
      ) : (
        <div className="table-scroll">
          <table className="tracks-table">
            <thead>
              <tr>
                <th scope="col">#</th>
                <th scope="col">Трек</th>
                <th scope="col">Прослушивания</th>
                <th scope="col">Пропуски</th>
                <th scope="col">Слушатели</th>
                <th scope="col">Время</th>
              </tr>
            </thead>
            <tbody>
              {visibleTracks.map((track, index) => (
                <tr key={track.trackId || `${track.artist}-${track.title}`}>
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
                  <td>{formatNumber(track.playComplete)}</td>
                  <td>{formatNumber(track.skips)}</td>
                  <td>{plural(track.uniqueListeners, 'слушатель', 'слушателя', 'слушателей')}</td>
                  <td>{formatMinutes(track.listeningMinutes)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </article>
  )
}
