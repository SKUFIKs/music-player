# Система рекомендаций

Актуальное описание серверной и клиентской частей рекомендаций в `music-player`.
В проекте работают две ветки выдачи:

- legacy/Stage 3 — `GET /api/v1/recommendations/wave`;
- Stage 4 session wave — `GET /api/v1/wave/next`.

Обе используют общий каталог, телеметрию, реакции, дизлайки, impressions и
метрики, но различаются профилем, retrieval, ранжированием и сессиями.

## Компоненты

| Компонент | Где находится |
| --- | --- |
| HTTP API | `backend/internal/transport/http` |
| Сервис рекомендаций | `backend/internal/recommendation` |
| PostgreSQL-репозиторий | `backend/internal/storage/postgres/recommendations.go` |
| Доменные модели | `backend/internal/domain/recommendation.go` |
| YouTube-клиент | `backend/internal/youtube` |
| Android-клиент волны | `client/composeApp/src/commonMain/kotlin/app/music/ui/AppViewModel.kt` |

## Схема данных

Рекомендательные миграции:

- `00002_stage3_reco_playlists_lyrics.sql`;
- `00005_stage4_recommendation.sql`;
- `00006_recommendation_settings.sql`;
- `00007_stage4_dislike_filters.sql`.

### Каталог и граф

- `tracks`: канонический трек; в Stage 4 добавлены `artist_id`, `genres`,
  `tags`, `release_year`, `popularity`, `updated_at`.
- `track_sources`: внешние источники (`yt_music`, `soundcloud`).
- `similar_tracks_cache`: рёбра `yt_related`/`deezer`, external id, длительность
  и обложка цели.
- `artist_relations_cache`: кэш похожих артистов Deezer.

### Поведение

- `user_track_reactions`: текущая реакция `1/-1`; при снятии строка удаляется.
- `listening_events`: `play_complete`, `complete`→нормализуется в
  `play_complete`, `skip`, `soft_skip`, `repeat`, `like`, `dislike`,
  `add_to_playlist`, `listen_percent`, `listened_ms`, `duration_ms`,
  `session_id`, `recommendation_id`.
- `user_dislikes`: жёсткий бан трека, артиста, `song_key` или `external_id`;
  unique partial indexes по `(user_id, track_id)`, `(user_id, artist_id)`,
  `(user_id, song_key)` и `(user_id, external_id)`.
- `user_profiles`: сохранённый Stage 4 профиль — `top_genres`, `top_artists`,
  `recent_seeds`, `updated_at`.
- `recommendation_impressions`: каждый выданный элемент с UUIDv7 id, batch id,
  bucket, provider, позицией и временем показа.
- `recommendation_settings`: singleton runtime-настроек legacy-движка,
  управляемый через admin API.

## Телеметрия и реакции

### `POST /api/v1/events`

Принимает батч до 200 событий. Поддерживает:

- `track_id` — UUID или известный `track_sources.external_id`;
- `event_type` — `complete`, `play_complete`, `skip`, `repeat`, `like`,
  `soft_skip`, `dislike`, `add_to_playlist`;
- `timestamp` или `occurred_at`;
- `listened_ms`, `duration_ms`; `listen_percent` вычисляется, если не задан;
- `session_id` на уровне батча;
- `recommendation_id` на уровне события.

Батч пишется одной транзакцией. После успешной записи live-сессия обновляется
best-effort. При отсутствии `session_id` сессия определяется по
`recommendation_id` через индекс выданных рекомендаций.
Событие `dislike` дополнительно записывает трек в `user_dislikes` с
`track_id`, `song_key` и `external_id`.

### `PUT /api/v1/tracks/{id}/reaction`

`1` — лайк, `-1` — дизлайк, `0` — снять реакцию. Для валидного impression
создаётся синтетическое outcome-событие. При `-1` трек добавляется в
`user_dislikes`; после трёх разных дизлайкнутых треков одного артиста
создаётся бан артиста.

### `POST /api/v1/dislikes/artist/{artist_id}`

Доступен любому авторизованному пользователю. Идемпотентно добавляет
пожизненный бан артиста по идентификатору или нормализованному имени.

### `POST /api/v1/tracks/{id}/related`

Приём `yt_related` связей (1–15 элементов, длительность 60–600 секунд).
Доступен любому авторизованному пользователю с лимитом 30 запросов в минуту
на пользователя (`429 RATE_LIMITED` и `Retry-After`).

## Профиль вкуса

### Legacy `TasteProfile`

- лайк / добавление в плейлист: `+5`;
- повтор: `+3`;
- дослушивание: `+2`;
- скип: `-2.5`;
- мягкий скип: `-0.8`;
- дизлайк: `-10`;
- затухание: `exp(-decay_lambda × days)`, по умолчанию `0.03`;
- горизонт 90 дней, недавние прослушивания 48 часов;
- два последовательных скипа в 15-минутном окне штрафуют артистов (`×0.2`);
- лайки/дизлайки берутся из реакций и `user_dislikes`, synthetic-события не
  считаются дважды.

Часть параметров legacy-движка изменяется runtime-настройками
`recommendation_settings` через:

- `GET /api/v1/admin/recommendations/settings`;
- `PUT /api/v1/admin/recommendations/settings`.

### Stage 4 `Stage4TasteProfile`

- like / add_to_playlist: `+3.0`;
- repeat: `+1.5`;
- complete: `+1.0`;
- skip: `-1.5`;
- soft_skip: `-0.8`;
- dislike: `-5.0`;
- затухание `exp(-RECO_DECAY_LAMBDA × days)`, по умолчанию `0.02`;
- горизонт 90 дней, до 20 top genres/artists, до 10 recent seeds.

Жанры формируются из `tracks.genres` и `tracks.tags`. Профиль сохраняется при
каждой выдаче `/wave/next` и периодическим воркером с интервалом
`RECO_PROFILE_REFRESH_INTERVAL`.

## Граф и внешние источники

- **Deezer**: до 8 seed-артистов (top/favorite/recent), до 5 похожих артистов,
  до 5 треков на артиста; rate limit 350 мс; ошибки не ломают волну.
- **yt_related**: краудсорсинг связей.
- **Co-occurrence**: общие треки в доступных пользователю плейлистах.
- **TTL**: Stage 4 использует рёбра не старше 7 дней; enricher получает
  `min(RECO_CACHE_TTL_DAYS, 7d)`.

## Legacy-пайплайн

`GET /api/v1/recommendations/wave?limit=20`:

1. `LoadDataset` читает реакции, события за 90 дней, прослушивания, каталог,
   источники, граф, доступные плейлисты, `user_dislikes` и impressions за
   последние `RECO_IMPRESSION_COOLDOWN_HOURS` часов (по умолчанию 24).
2. Buckets: `graph_discovery 40%`, `familiar 30%`, `social 20%`,
   `exploration 10%`.
3. Cold start при менее чем трёх позитивных сигналах; fallback на Deezer chart.
4. Anti-clump: один артист не чаще раза в окне 4 трека.
5. Перед возвратом сохраняются impressions.

## Stage 4-пайплайн

`GET /api/v1/wave/next?session_id=<uuid>&limit=10`:

1. `LoadDataset` + best-effort Deezer enrichment.
2. `Stage4TasteProfile`.
3. `CandidateGenerator`, пул 200:
   - 50% graph — свежие `yt_related`/`deezer` от recent/session/favorite seeds;
   - 30% content — совпадение жанров и артистов;
   - 20% exploration — непрослушанные треки, популярность, смежные жанры,
     свежесть.
   - Если после фильтрации меньше `limit × 2`, пул добирается кандидатами
     2-го уровня графа (похожие на похожие) и треками смежных жанров.
4. `TrackRanker`:

```text
base  = 0.4 × GenreMatch + 0.3 × ArtistWeight + 0.3 × Similarity
base  = base × ArtistSessionPenalty
final = base × (1 + jitter × (2×random - 1))
```

5. Anti-clump окно 4 и ограничение `limit`.
6. Cold start: если нет позитивных сигналов/seeds, используется популярный
   каталог; chart fallback — если пул пуст.
7. Impressions сохраняются до ответа, затем обновляется `SessionStore`.

## Фильтрация и защита от повторов

Исключаются:

- дизлайкнутые треки и артисты;
- варианты метаданных дизлайкнутого трека по `song_key` и `external_id`
  (включая chart fallback/cold start);
- прослушивания за 48 часов;
- impressions пользователя за `RECO_IMPRESSION_COOLDOWN_HOURS` часов
  (по умолчанию 24);
- выданные в текущей Stage 4 сессии треки.

Нормализация `songKey` удаляет содержимое `(...)`, `[...]`, `{...}`,
пунктуацию, регистр и шумовые слова (`official`, `video`, `audio`, `lyrics`,
`hd`, `4k`, `remastered`, `radio`, `edit`, `version`, `feat`, `ft`, `prod`);
`songKey` собирается из пары нормализованных артиста и названия с
отсортированными уникальными токенами и разделителем `|`, поэтому
`Blind [Radio Edit] (feat. Emmi)` и
`Blind (feat. Emmi) (Radio Edit)` считаются одной песней.

## Live-сессия Stage 4

In-memory `SessionStore`:

- ключ `(user_id, session_id)`, TTL 12 часов (`RECO_SESSION_TTL`);
- хранит served keys, `recommendation_id→session`, seeds, штрафы и бусты;
- 1 скип → штраф артисту `×0.4` и seed-источнику `×0.5` до конца сессии;
- 2 последовательных скипа с общим жанром → `GenreMatch ×0.3`;
- 2 последовательных скипа без жанров → кластер seed-ов `×0.25`;
- like/add_to_playlist/complete/repeat → буст жанра `×1.3` (максимум 3.0);
- состояние не разделяется между инстансами и теряется при рестарте, но
  выданные за 24 часа треки дополнительно исключаются по impressions из БД.

## Impressions и статистика

Каждому элементу присваивается UUIDv7 `recommendation_id`; `batch_id` общий на
выдачу. Реакции и события атрибутируются только при совпадении пользователя,
impression и трека. Невалидный id записывается как `NULL`.

`GET /api/v1/admin/recommendations/stats` доступен администратору и возвращает
группы bucket/provider, daily-серию и top tracks с impression/outcome rates.

## Клиент

- при старте волны генерируется UUIDv4 `session_id`;
- пачки по 20, автодогрузка при остатке ≤3, один `session_id` на все пачки;
- если после матчинга в пачке меньше 5 валидных треков, выполняется до трёх
  последовательных догрузок с паузой 1.5 с;
- metadata-only Deezer-трек ищется через backend search; строгий матчер
  проверяет окно ±20с, границы слов в названии и совместимость артиста;
- локальный чёрный список SQLDelight + in-memory по `track_id`, `artist_id`,
  `song_key`; проверяется до и после Deezer→YouTube матчинга;
- `QueueItem` хранит `recommendation_id`;
- `TrackEventTracker`: `play_complete` с 75%, `skip` после 1–20 секунд,
  `soft_skip` после 20 секунд и до 50% длительности, `repeat` после
  завершения;
- SQLDelight-очередь отправляет батчи по 100 с retry и flush каждые 30 секунд;
- критичные события (`like`, `dislike`, `skip`) инициируют немедленный flush,
  а перед каждым `/wave/next` очередь обязательно сбрасывается (ошибка flush
  не блокирует волну);
- dislike и два скипа подряд обрезают непроигранный хвост локальной очереди и
  запрашивают свежую пачку;
- явный бан артиста доступен в плеере и сразу убирает его треки из очереди;
- ExoPlayer: AAC/M4A приоритетнее Opus; буфер 30–90с, старт 4с, rebuffer 8с.

## Конфигурация

| ENV | Default | Назначение |
| --- | ---: | --- |
| `RECO_DEEZER_ENABLED` | `true` | Deezer enricher/chart |
| `RECO_CACHE_TTL_DAYS` | `14` | TTL кэша графа |
| `RECO_DECAY_LAMBDA` | `0.02` | Stage 4 time decay |
| `RECO_IMPRESSION_COOLDOWN_HOURS` | `24` | окно исключения недавних показов |
| `RECO_SESSION_TTL` | `12h` | TTL live-сессии |
| `RECO_PROFILE_REFRESH_INTERVAL` | `1h` | пересчёт профилей |
| `RECO_WAVE_POOL_SIZE` | `200` | размер пула |
| `RECO_GENRE_WEIGHT` | `0.4` | вес GenreMatch |
| `RECO_ARTIST_WEIGHT` | `0.3` | вес ArtistWeight |
| `RECO_SIMILARITY_WEIGHT` | `0.3` | вес Similarity |
| `RECO_JITTER_FRACTION` | `0.08` | ±jitter |

## Метрики

- `reco_wave_requests_total{cold_start}`;
- `reco_wave_generation_duration_seconds`;
- `reco_items_served_total{bucket,provider}`;
- `reco_outcomes_total{bucket,provider,outcome}`;
- `reco_related_ingested_total{provider}`;
- `reco_external_api_requests_total{provider,status}`;
- `reco_cache_events_total{cache,result}`;
- `music_events_ingested_total{event_type}`.

## Ограничения

- сессии Stage 4 не переживают рестарт и не распределены между инстансами;
- legacy и Stage 4 имеют разные профили и buckets;
- `LoadDataset` читает широкий снимок БД;
- внешние Deezer/YouTube являются best-effort;
- metadata-only кандидат требует успешного клиентского сопоставления с
  YouTube Music.
