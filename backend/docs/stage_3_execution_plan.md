# Stage 3: рабочий план и контракты интеграции

Основано на `stage_3_recommendations_telemetry_playlists_specification.md`.
Документ фиксирует границы агентов и точные контракты, по которым
разрабатываются backend и KMP-клиент.

## 1. Поток работ

1. `backend-db-playlists` — миграция, плейлисты, их права и позиции треков.
2. `backend-reco-engine` — рекомендации, Deezer/related, impressions,
   атрибуция, admin stats, метрики и ENV.
3. `backend-lyrics` — LRCLIB, кэш и endpoint текстов.
4. `client-queue-extractor` — API/SQLDelight, relatedItems, очередь,
   автопереход, prefetch 75%, LRC-парсер.
5. `client-ui-stage3` — «Волна», плейлисты в «Медиатеке», добавление в
   плейлист и панель текстов.
6. Интеграция — общие файлы маршрутизации/DI, OpenAPI, сквозные тесты,
   Docker/Postgres, unit-тесты и APK.

## 2. Общие правила

- Все ошибки: `{"error":{"code":"...","message":"..."}}`.
- UUID первичных сущностей — UUIDv7.
- Временные метки в JSON — UTC RFC3339.
- Временные ссылки на аудиопотоки не сохраняются.
- `EXTERNAL_API_PROXY` — необязательный HTTP URL для Deezer и LRCLIB.
- В `docker-compose.yml` пробрасываются `EXTERNAL_API_PROXY`,
  `RECO_DEEZER_ENABLED`, `RECO_CACHE_TTL_DAYS`; тестовые значения не должны
  содержать реальных секретов.
- Публичные пути новых ручек — под `/api/v1`; все требуют Bearer JWT, кроме
  явно указанных.

## 3. Плейлисты

### Модель ответа

Краткая форма:

```json
{
  "id": "uuid",
  "owner_id": "uuid",
  "owner_username": "alex",
  "title": "Дорога",
  "is_collaborative": false,
  "track_count": 2,
  "created_at": "2026-12-26T10:00:00Z",
  "updated_at": "2026-12-26T10:05:00Z"
}
```

Детали (`GET /api/v1/playlists/{id}`) содержат те же поля и:

```json
{
  "tracks": [
    {
      "track_id": "uuid",
      "artist": "Artist",
      "title": "Title",
      "album": "",
      "duration_sec": 180,
      "cover_url": "",
      "position": 1,
      "added_by": "uuid-or-null",
      "added_at": "2026-12-26T10:01:00Z",
      "sources": [{"provider": "yt_music", "external_id": "id"}]
    }
  ]
}
```

### Ручки

- `GET /api/v1/playlists` -> `200 {"items":[краткая форма]}`. Свои плейлисты и
  все совместные (`is_collaborative = true`) чужие плейлисты; сортировка
  `updated_at DESC, id DESC`.
- `POST /api/v1/playlists` (`{"title":"...","is_collaborative":false}`) ->
  `201` краткая форма. `title`: 1..200 символов после trim, не пустой.
- `GET /api/v1/playlists/{id}` -> `200` детальная форма. Доступ: владелец или
  любой аутентифицированный пользователь, если `is_collaborative = true`.
  Нет плейлиста -> `404 PLAYLIST_NOT_FOUND`; чужой закрытый -> `403 FORBIDDEN`.
- `PATCH /api/v1/playlists/{id}` (`{"title":"..."?, "is_collaborative": bool?}`,
  хотя бы одно поле) -> `200` краткая форма, только владелец. Ошибки:
  `404 PLAYLIST_NOT_FOUND`, `403 FORBIDDEN`, `400 VALIDATION_ERROR`.
- `DELETE /api/v1/playlists/{id}` -> `204`, только владелец.
- `POST /api/v1/playlists/{id}/tracks` (`{"track_id":"uuid"}`) -> `201
  {"track_id":"uuid","position":N}`. Владелец или любой пользователь для
  совместного плейлиста. Позиции начинаются с 1 и идут без пропусков.
  Ошибки: `404 PLAYLIST_NOT_FOUND`, `403 FORBIDDEN`, `404 TRACK_NOT_FOUND`,
  `409 PLAYLIST_TRACK_EXISTS`.
- `DELETE /api/v1/playlists/{id}/tracks/{trackId}` -> `204`; права те же.
  После удаления позиции оставшихся треков перенумеровываются с 1.
  Ошибки: `404 PLAYLIST_NOT_FOUND`, `403 FORBIDDEN`,
  `404 PLAYLIST_TRACK_NOT_FOUND`.

Проверка доступа к закрытому чужому плейлисту во всех операциях — `403`.

## 4. Рекомендации

### `GET /api/v1/recommendations/wave?limit=20`

- `limit` по умолчанию `20`, допустим `1..50`; иначе `400 VALIDATION_ERROR`.
- Ответ `200`:

```json
{
  "batch_id": "uuid",
  "cold_start": false,
  "items": [
    {
      "recommendation_id": "uuid",
      "track_id": "uuid-or-null",
      "artist": "Artist",
      "title": "Title",
      "duration_sec": 180,
      "cover_url": "",
      "source_bucket": "graph_discovery",
      "graph_provider": "yt_related",
      "sources": [{"provider": "yt_music", "external_id": "..."}]
    }
  ]
}
```

- Каждый выданный item сразу пишется в `recommendation_impressions` со своим
  UUIDv7 `id`, общим `batch_id`, `rank_position` с 1, `source_bucket`,
  `graph_provider`, `predicted_score`, `shown_at`.
- `source_bucket`: `graph_discovery|familiar|social|exploration|cold_start`.
- `graph_provider`: `yt_related|deezer|cooccurrence|social|chart|none`.
- Признаки холодного старта: суммарный положительный вес пользователя
  (`like`, `repeat`, `play_complete`) less 3 событий/реакций. При недостатке
  кандидатов бакет добирается из оставшихся кандидатов без нарушения фильтров.
- Алгоритм: time decay `exp(-0.03 * days_ago)`, веса `like +5`, `repeat +3`,
  `play_complete +2`, `skip -2.5`, `dislike -10`; для like/dislike брать
  `user_track_reactions`, для остальных — `listening_events`; горизонт 90
  дней. Сессионный штраф: >=2 `skip` за 15 минут подряд -> artist multiplier
  0.2. Исключить dislike-треки и игравшие за 48 часов. Не ставить одного
  исполнителя чаще одного раза в 4 позиции (повтор допустим не раньше чем
  через 3 других трека).
- Целевые доли для limit 20: 8 graph_discovery, 6 familiar, 4 social,
  2 exploration; для другого limit распределять пропорционально с
  детерминированным округлением.

### `POST /api/v1/tracks/{id}/related`

Request:

```json
{
  "provider": "yt_related",
  "items": [
    {
      "external_id": "...",
      "artist": "...",
      "title": "...",
      "duration_sec": 210,
      "cover_url": "..."
    }
  ]
}
```

- `provider` только `yt_related`; `items` 1..15; `duration_sec` 60..600;
  `external_id`, `artist`, `title` не пустые. Ошибка -> `400 VALIDATION_ERROR`.
- Нет трека `{id}` -> `404 TRACK_NOT_FOUND`.
- Upsert в `similar_tracks_cache` с `target_external_id`, `target_duration_sec`,
  `target_cover_url`; ответ `202 {"ingested": N}` (число принятых элементов).

### Атрибуция `recommendation_id`

- `POST /api/v1/events`: у элемента появилось опциональное
  `"recommendation_id": "uuid-or-null"`. Событие сохраняется всегда; если
  impression не найден, не принадлежит пользователю или track_id impression
  заполнен и не совпадает с событием — `recommendation_id` сохраняется как
  `NULL`, метрика не растёт (пакет не отклоняется).
- `PUT /api/v1/tracks/{id}/reaction`: request
  `{"reaction": 1|-1|0, "recommendation_id": "uuid-or-null"}`. Для `reaction=1`
  или `-1` с валидным impression backend в той же транзакции добавляет
  `listening_events` с `event_type=like|dislike`, `listen_percent=100|0`,
  `recommendation_id` и инкрементирует `reco_outcomes_total`. При `reaction=0`
  outcome не создаётся. Невалидный/чужой `recommendation_id` игнорируется,
  реакция всё равно сохраняется.
- Клиент для like/dislike трека из волны вызывает reaction endpoint с
  `recommendation_id` и НЕ дублирует like/dislike отдельным `/events`.
  `play_complete`, `skip`, `repeat` для волны отправляются через `/events` с
  тем же `recommendation_id`.

### `GET /api/v1/admin/recommendations/stats?days=7` (admin)

- `days` по умолчанию 7, допустим `1..365`; иначе `400 VALIDATION_ERROR`.
- Ответ `200`:

```json
{
  "days": 7,
  "groups": [
    {
      "source_bucket": "graph_discovery",
      "graph_provider": "yt_related",
      "impressions": 10,
      "play_complete": 5,
      "skips": 2,
      "likes": 1,
      "dislikes": 0,
      "completion_rate": 0.5,
      "skip_rate": 0.2,
      "like_rate": 0.1
    }
  ]
}
```

`completion_rate=play_complete/impressions`, `skip_rate=skips/impressions`,
`like_rate=likes/impressions`; при нулевых impressions — `0`. Сортировка
`source_bucket ASC, graph_provider ASC`.

## 5. Тексты песен

### `GET /api/v1/tracks/{id}/lyrics`

- Нет трека -> `404 TRACK_NOT_FOUND`.
- `200`:

```json
{
  "track_id": "uuid",
  "synced_lyrics": "[00:12.34] ...",
  "plain_lyrics": "...",
  "instrumental": false
}
```

- Сначала `track_lyrics`; hit -> `200` + `reco_cache_events_total{cache="lyrics",result="hit"}`.
- Miss -> запрос `GET https://lrclib.net/api/get?artist_name=...&track_name=...&duration=...`
  с `User-Agent: MusicPlayerBackend/1.0`, таймаутом и опциональным proxy;
  статус внешнего запроса учитывается в `reco_external_api_requests_total{provider="lrclib",status="..."}`.
- Успешный ответ и `404` от LRCLIB кэшируются в `track_lyrics` (miss также
  записывается пустыми строками/instrumental=false). Сетевые/5xx ошибки не
  кэшируются и возвращают `502 {"error":{"code":"LYRICS_PROVIDER_UNAVAILABLE",...}}`.

## 6. Клиентские контракты

Новые доменные модели (`app.music.domain`):

- `QueueItem(track: Track, recommendationId: String? = null)`
- `RecommendationItem(recommendationId, track, sourceBucket, graphProvider)`
- `RecommendationWave(batchId, coldStart, items)`
- `RelatedTrack(externalId, artist, title, durationSec, coverUrl)`
- `Playlist(...)`, `PlaylistTrack(...)`, `Lyrics(trackId, syncedLyrics,
  plainLyrics, instrumental)`, `LyricLine(timeMs, text)`.
- `ListeningEvent.recommendationId: String? = null`.
- `ResolvedAudioStream.relatedTracks: List<RelatedTrack> = emptyList()`.
- `PlaybackState`: добавляются `queueItems: List<QueueItem>`,
  `currentRecommendationId: String?`; существующие `queue/currentTrack` поля
  сохраняются для совместимости.

`MusicRepository`:

- `recommendationWave(limit = 20)`
- `submitRelatedTracks(trackId, items)`
- `playlists()`, `createPlaylist`, `playlist(id)`, `updatePlaylist`,
  `deletePlaylist`, `addTrackToPlaylist`, `removeTrackFromPlaylist`
- `lyrics(trackId)`
- overload `setReaction(trackId, reaction, recommendationId)`

`AudioPlayerController`:

- `playQueue(items: List<QueueItem>, startIndex: Int = 0)`
- `appendQueue(items: List<QueueItem>)`
- старый `play(track, queue)` сохраняется.
- Очередь хранит `QueueItem`; при 75% текущего трека prefetch следующего
  (sync + resolve URL в память), автопереход на следующий трек, URL не
  сохраняется.

`LrcParser` (`app.music.lyrics`): `parse(raw): List<LyricLine>`,
`activeLineIndex(lines, positionMs): Int` и
`formatTimeMs(positionMs)` используются UI-панелью текстов.

Клиентские ограничения:

- всё сетевое/БД выполняется вне Main;
- `recommendationId` сохраняется в SQLDelight `pending_events`;
- `like`/`dislike` для волны отправляются через reaction endpoint, а
  `play_complete`/`skip`/`repeat` — через очередь событий;
- `relatedItems` отправляются максимум 15, только 60..600 сек.

## 7. Метрики Prometheus

`internal/telemetry.Metrics` получает методы/коллекторы:

- `reco_wave_requests_total{cold_start}`
- `reco_wave_generation_duration_seconds`
- `reco_items_served_total{bucket,provider}`
- `reco_outcomes_total{bucket,provider,outcome}`
- `reco_related_ingested_total{provider}`
- `reco_external_api_requests_total{provider,status}`
- `reco_cache_events_total{cache,result}`

Все регистрируются в изолированном registry.

## 8. Проверки приёмки

- Backend unit/integration с PostgreSQL 17: миграция Up/Down, плейлисты,
  scoring/бакеты/анти-слипание, Deezer/LRCLIB mock HTTP, полный цикл
  `wave -> event(recommendation_id)/reaction -> stats + metrics`.
- `api/openapi.yaml` валиден Redocly.
- Client: `testDebugUnitTest` (Scoring не относится к клиенту; очередь,
  prefetch, related, LRC, UI state), `assembleDebug`.
- Полный Docker Compose стенд и Prometheus target `up`.
