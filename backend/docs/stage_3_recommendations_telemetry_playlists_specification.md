# SPEC_STAGE_3: Собственный движок рекомендаций, мониторинг качества, плейлисты и тексты (LRCLIB)

Этот документ описывает требования и план реализации **Этапа 3** для Go-бэкенда и KMP-клиента (Android).

Ключевые цели этапа:
1. Построить **собственную систему рекомендаций («Моя волна»)** на PostgreSQL + Go без платных API-ключей (краудсорсинг `relatedItems` из `NewPipeExtractor` + открытый Deezer Public API + социальный граф друзей).
2. Внедрить **сквозную атрибуцию и сбор статистики рекомендаций** (impressions → outcomes) в PostgreSQL и Prometheus, чтобы в реальном времени измерять Skip Rate, Completion Rate и Like Rate по каждому алгоритму и источнику.
3. Реализовать **личные и совместные плейлисты**, **полноценную очередь с предзагрузкой (prefetch)** на клиенте и **синхронизированные тексты песен (LRCLIB)**.

---

## 1. Миграция базы данных (`backend/migrations/00002_stage3_reco_playlists_lyrics.sql`)

```sql
-- +goose Up

-- 1. Расширение графа похожести треков (поддержка yt_related, deezer, cooccurrence и готовых videoId)
ALTER TABLE similar_tracks_cache
    ADD COLUMN IF NOT EXISTS target_external_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS target_duration_sec INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS target_cover_url TEXT NOT NULL DEFAULT '';

-- 2. Кэш похожих артистов (Deezer Public API, TTL 30 дней)
CREATE TABLE artist_relations_cache (
    source_artist_norm TEXT NOT NULL,
    target_artist      TEXT NOT NULL,
    target_artist_norm TEXT NOT NULL,
    deezer_artist_id   BIGINT NOT NULL DEFAULT 0,
    match_score        REAL NOT NULL DEFAULT 0.5,
    fetched_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (source_artist_norm, target_artist_norm)
);
CREATE INDEX idx_artist_relations_fetched ON artist_relations_cache(fetched_at);

-- 3. Показы рекомендаций (Impressions) для атрибуции и аналитики качества
CREATE TABLE recommendation_impressions (
    id              UUID PRIMARY KEY, -- UUIDv7
    batch_id        UUID NOT NULL,    -- UUIDv7 одной выдачи волны
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    track_id        UUID REFERENCES tracks(id) ON DELETE SET NULL,
    artist          TEXT NOT NULL,
    title           TEXT NOT NULL,
    source_bucket   TEXT NOT NULL CHECK (source_bucket IN ('graph_discovery', 'familiar', 'social', 'exploration', 'cold_start')),
    graph_provider  TEXT NOT NULL CHECK (graph_provider IN ('yt_related', 'deezer', 'cooccurrence', 'social', 'chart', 'none')),
    rank_position   SMALLINT NOT NULL,
    predicted_score REAL NOT NULL DEFAULT 0,
    shown_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_reco_impressions_user_time ON recommendation_impressions(user_id, shown_at DESC);
CREATE INDEX idx_reco_impressions_bucket_time ON recommendation_impressions(source_bucket, graph_provider, shown_at DESC);

-- 4. Привязка событий прослушивания к конкретному показу рекомендации
ALTER TABLE listening_events
    ADD COLUMN IF NOT EXISTS recommendation_id UUID REFERENCES recommendation_impressions(id) ON DELETE SET NULL;
CREATE INDEX idx_listening_events_reco_id ON listening_events(recommendation_id) WHERE recommendation_id IS NOT NULL;

-- 5. Кэш синхронизированных текстов песен (LRCLIB)
CREATE TABLE track_lyrics (
    track_id      UUID PRIMARY KEY REFERENCES tracks(id) ON DELETE CASCADE,
    synced_lyrics TEXT NOT NULL DEFAULT '',
    plain_lyrics  TEXT NOT NULL DEFAULT '',
    instrumental  BOOLEAN NOT NULL DEFAULT false,
    provider      TEXT NOT NULL DEFAULT 'lrclib',
    fetched_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS track_lyrics;
DROP INDEX IF EXISTS idx_listening_events_reco_id;
ALTER TABLE listening_events DROP COLUMN IF EXISTS recommendation_id;
DROP TABLE IF EXISTS recommendation_impressions;
DROP TABLE IF EXISTS artist_relations_cache;
ALTER TABLE similar_tracks_cache
    DROP COLUMN IF EXISTS target_cover_url,
    DROP COLUMN IF EXISTS target_duration_sec,
    DROP COLUMN IF EXISTS target_external_id;
```

---

## 2. Новые переменные окружения бэкенда (ENV)

| Переменная | Обязательная | По умолчанию | Описание |
| :--- | :---: | :--- | :--- |
| `EXTERNAL_API_PROXY` | Нет | `""` | Опциональный HTTP-прокси для исходящих запросов бэкенда к Deezer/LRCLIB (удобно при локальном запуске; на `prod-2-de` оставить пустым) |
| `RECO_DEEZER_ENABLED` | Нет | `true` | Включить обогащение кандидатов через Deezer Public API |
| `RECO_CACHE_TTL_DAYS` | Нет | `14` | TTL кэша `similar_tracks_cache` и `artist_relations_cache` |

---

## 3. Архитектура рекомендательного движка и сбора статистики

### 3.1 Профиль вкусов с затуханием по времени (Time Decay)
Для пользователя рассчитывается вес каждого трека и исполнителя по `user_track_reactions` и `listening_events` за последние 90 дней:

$$\text{score} = \sum \left(\text{event\_weight} \times e^{-\lambda \cdot \text{days\_ago}}\right), \quad \lambda = 0.03$$

* **Веса событий:** `like = +5.0`, `repeat = +3.0`, `play_complete = +2.0`, `skip = -2.5`, `dislike = -10.0` (плюс жёсткое исключение трека).
* **Сессионный штраф:** если за последние 15 минут у пользователя было $\ge 2$ событий `skip` подряд, артисты этих треков получают временный множитель `0.2` в текущей генерации волны.

### 3.2 Источники кандидатов (без API-ключей)
1. **Краудсорсинг `yt_related` (клиент → сервер):** при резолве любого трека `NewPipeExtractor` возвращает `relatedItems`. Клиент фильтрует их (длительность 60–600 сек) и фоном отправляет до 15 похожих треков в `POST /api/v1/tracks/{id}/related`. Бэкенд сохраняет их в `similar_tracks_cache` (`provider = 'yt_related'`) вместе с `target_external_id`.
2. **Deezer Public API (`deezer`):** бэкенд асинхронно (с rate-limit не чаще 3 req/s и кэшированием в `artist_relations_cache`) подтягивает похожих артистов (`/artist/{id}/related`) и их топ-треки (`/artist/{id}/top`) для топ-артистов пользователя.
3. **Социальный граф (`social`):** вычисляется пересечение вкусов (коэффициент Жаккара по лайкнутым трекам и топ-артистам) между текущим пользователем и другими пользователями БД; неслушанные лайки ближайших друзей попадают в кандидаты.
4. **Co-occurrence (`cooccurrence`):** треки, часто встречающиеся в одних и тех же плейлистах с любимыми треками пользователя.

### 3.3 Сборка пачки «Моей волны» (`limit = 20`)
* **40%** — `graph_discovery` (кандидаты из `yt_related` + `deezer`, ранжированные по числу ссылающихся любимых треков).
* **30%** — `familiar` (другие треки любимых артистов + проверенные лайки, не игравшие $>7$ дней).
* **20%** — `social` (неслушанные лайки друзей с наибольшим совпадением вкусов).
* **10%** — `exploration` (менее очевидные соседи из графа 2-го порядка).
* **Холодный старт (`cold_start`):** если у пользователя $< 3$ позитивных событий, отдаются самые популярные треки среди друзей в БД, а если база пуста — Deezer Chart (`/chart/0/tracks`).
* **Фильтры:** исключить все `dislike` треки и всё, что играло за последние 48 часов; развести треки так, чтобы один исполнитель не встречался чаще 1 раза в 4 позиции.

### 3.4 Сквозная атрибуция и статистика рекомендаций
1. При генерации пачки волны бэкенд **сразу записывает каждый выданный трек** в `recommendation_impressions` и возвращает клиенту его `recommendation_id` вместе с `source_bucket` и `graph_provider`.
2. Когда пользователь слушает, дослушивает, пропускает, лайкает или дизлайкает трек из волны, клиент передаёт этот `recommendation_id` в `POST /api/v1/events` (и в `PUT /api/v1/tracks/{id}/reaction`).
3. Бэкенд при приёме события с `recommendation_id` находит соответствующий `impression` и инкрементирует Prometheus-метрику `reco_outcomes_total{bucket, provider, outcome}`.

---

## 4. Метрики Prometheus (порт `:9090`, `/metrics`)

Добавить в `internal/telemetry`:

| Метрика | Тип | Лейблы | Назначение |
| :--- | :--- | :--- | :--- |
| `reco_wave_requests_total` | Counter | `cold_start` (`true`/`false`) | Количество запросов «Моей волны» |
| `reco_wave_generation_duration_seconds` | Histogram | — | Время расчёта и сборки пачки волны |
| `reco_items_served_total` | Counter | `bucket`, `provider` | Сколько треков выдано из каждого бакета и источника |
| `reco_outcomes_total` | Counter | `bucket`, `provider`, `outcome` | Реакции пользователей (`play_complete`, `skip`, `repeat`, `like`, `dislike`) — база для расчёта Skip Rate и Completion Rate в Grafana |
| `reco_related_ingested_total` | Counter | `provider` | Сколько связей графа прислали клиенты / подтянул Deezer |
| `reco_external_api_requests_total` | Counter | `provider`, `status` | Запросы бэкенда к `deezer` и `lrclib` |
| `reco_cache_events_total` | Counter | `cache`, `result` | `cache`: `similar`/`artist`/`lyrics`, `result`: `hit`/`miss` |

---

## 5. Новые и обновлённые контракты API (обновить `backend/api/openapi.yaml`)

Все эндпоинты требуют `Bearer` JWT (кроме отдельно помеченных).

### 5.1 Рекомендации и статистика
* **`GET /api/v1/recommendations/wave?limit=20`**
  * Response `200 OK`:
    ```json
    {
      "batch_id": "uuid",
      "cold_start": false,
      "items": [
        {
          "recommendation_id": "uuid",
          "track_id": "uuid-or-null",
          "artist": "Валентин Стрыкало",
          "title": "Наше лето",
          "duration_sec": 209,
          "cover_url": "https://...",
          "source_bucket": "graph_discovery",
          "graph_provider": "yt_related",
          "sources": [
            { "provider": "yt_music", "external_id": "abc123XYZ" }
          ]
        }
      ]
    }
    ```
* **`POST /api/v1/tracks/{id}/related`**
  * Приём краудсорсинговых `relatedItems` от клиента.
  * Request: `{"provider": "yt_related", "items": [{"external_id": "...", "artist": "...", "title": "...", "duration_sec": 210, "cover_url": "..."}]}`
  * Response `202 Accepted`: `{"ingested": 12}`
* **`GET /api/v1/admin/recommendations/stats?days=7`** *(только `admin`)*
  * Сводная статистика качества рекомендаций из `recommendation_impressions` + `listening_events` за последние `days` дней, сгруппированная по `source_bucket` и `graph_provider`: `impressions`, `play_complete`, `skips`, `likes`, `dislikes`, `completion_rate`, `skip_rate`, `like_rate`.
* **Обновление `POST /api/v1/events` и `PUT /api/v1/tracks/{id}/reaction`:**
  * Добавить опциональное поле `"recommendation_id": "uuid"` (обратная совместимость сохраняется — если трек включён из поиска, поле `null`).

### 5.2 Плейлисты
* `GET /api/v1/playlists` — список своих и доступных совместных плейлистов.
* `POST /api/v1/playlists` — создать (`{"title": "...", "is_collaborative": false}`).
* `GET /api/v1/playlists/{id}` — детали плейлиста + упорядоченный список треков с `sources`.
* `PATCH /api/v1/playlists/{id}` — переименовать / сменить флаг `is_collaborative` (только владелец).
* `DELETE /api/v1/playlists/{id}` — удалить (только владелец).
* `POST /api/v1/playlists/{id}/tracks` — добавить `track_id` (владелец или любой друг, если `is_collaborative = true`).
* `DELETE /api/v1/playlists/{id}/tracks/{trackId}` — удалить трек из плейлиста.

### 5.3 Тексты песен (LRCLIB)
* **`GET /api/v1/tracks/{id}/lyrics`**
  * Ищет в `track_lyrics`; если нет — запрашивает `https://lrclib.net/api/get?artist_name=...&track_name=...&duration=...`, кэширует в БД (включая пустой/instrumental результат, чтобы не спамить внешний API) и отдаёт клиенту.
  * Response `200 OK`: `{"track_id": "...", "synced_lyrics": "[00:12.34] ...", "plain_lyrics": "...", "instrumental": false}`

---

## 6. Требования к KMP-клиенту (`client/`)

1. **Полноценная очередь и фоновый Prefetch:**
   * В `AudioPlayerController` хранить очередь (`List<QueueItem>`, где `QueueItem` содержит `Track` и опциональный `recommendationId`).
   * Когда текущий трек достигает 75% длительности, клиент в фоне готовит следующий трек: если у него нет `yt_music` source (пришёл из Deezer), находит его через `NewPipeExtractor` (`music_songs`), вызывает `POST /api/v1/tracks/resolve-sync` и резолвит аудио-URL для бесшовного перехода.
2. **Краудсорсинг `relatedItems`:**
   * В `NewPipeAudioSourceProvider` при вызове `StreamInfo.getInfo(...)` извлекать `relatedItems` (фильтр 60–600 сек, максимум 15 шт.) и асинхронно отправлять на `POST /api/v1/tracks/{id}/related`.
3. **Передача `recommendation_id`:**
   * Все события (`play_complete`, `skip`, `repeat`, `like`, `dislike`) для треков, запущенных из «Моей волны», должны сохраняться в SQLDelight и отправляться на бэкенд с соответствующим `recommendation_id`.
4. **UI (обновление навигации — 4 вкладки):**
   * **Волна** (главная вкладка): крупная кнопка запуска/паузы «Моей волны», индикатор текущей волны и список ближайшей очереди. Автоподгрузка следующей пачки, когда в очереди остаётся $\le 3$ треков. Нажатие «Не нравится» в режиме волны отправляет `dislike` с `recommendation_id` и мгновенно переключает на следующий трек.
   * **Поиск** (как в Этапе 2 + кнопка «Добавить в плейлист» в меню трека).
   * **Медиатека:** подвкладки «Избранное» и «Плейлисты» (создание личных/совместных плейлистов, просмотр, воспроизведение целиком).
   * **Настройки** (как в Этапе 2).
   * **Экран плеера:** добавить кнопку «Текст» (открывает панель с парсером LRC-таймкодов, подсветкой активной строки и автоскроллом; если `synced_lyrics` пуст — показывает `plain_lyrics`).

---

## 7. Декомпозиция задач для OpenCode (Этап 3)

Задачи бэкенда (`backend-db-playlists`, `backend-reco-engine`, `backend-lyrics`) и клиента (`client-queue-extractor`, `client-ui-stage3`) можно выполнять параллельными агентами.

### Агент 1: `backend-db-playlists`
* [ ] Добавить миграцию `00002_stage3_reco_playlists_lyrics.sql` и проверить `Up`/`Down`.
* [ ] Реализовать CRUD плейлистов и треков в плейлистах (с проверкой прав `owner` / `is_collaborative`).
* [ ] Добавить поддержку `recommendation_id` в `listening_events` и `reaction` + обновить `openapi.yaml`.
* **Критерий готовности:** интеграционные тесты плейлистов и миграций зелёные.

### Агент 2: `backend-reco-engine`
* [ ] Реализовать Time Decay скоринг, социальный граф друзей, сборку бакетов (40/30/20/10 + cold start) и анти-слипание артистов.
* [ ] Реализовать клиент Deezer Public API (с опциональным `EXTERNAL_API_PROXY` и кэшем `artist_relations_cache`) и ручку `POST /api/v1/tracks/{id}/related`.
* [ ] Реализовать запись `recommendation_impressions`, атрибуцию событий, все новые Prometheus-метрики (`reco_*`) и `GET /api/v1/admin/recommendations/stats`.
* **Критерий готовности:** unit-тесты на формулу скоринга, пропорции бакетов и анти-слипание; интеграционный тест полного цикла `wave -> event(recommendation_id) -> stats + metrics`.

### Агент 3: `backend-lyrics`
* [ ] Реализовать клиент LRCLIB (с `User-Agent` и опциональным `EXTERNAL_API_PROXY`), кэширование в `track_lyrics` и `GET /api/v1/tracks/{id}/lyrics`.
* [ ] Подключить метрики `reco_external_api_requests_total` и `reco_cache_events_total`.
* **Критерий готовности:** тесты с mock HTTP-сервером (попадание в кэш, промах, instrumental).

### Агент 4: `client-queue-extractor`
* [ ] Расширить Ktor API-клиент и SQLDelight (`recommendation_id` в `pending_events`, ручки `wave`, `related`, `playlists`, `lyrics`).
* [ ] Добавить извлечение `relatedItems` в `NewPipeAudioSourceProvider` и фоновую отправку на сервер.
* [ ] Реализовать очередь воспроизведения, автопереход на следующий трек и prefetch на 75% длительности.
* **Критерий готовности:** `./gradlew :composeApp:testDebugUnitTest` зелёный (включая тесты парсера LRC и очереди).

### Агент 5: `client-ui-stage3`
* [ ] Сверстать вкладку «Волна», раздел «Плейлисты» в «Медиатеке», диалог добавления трека в плейлист и панель синхронизированных текстов на экране плеера.
* [ ] Собрать `composeApp-debug.apk`.
* **Критерий готовности:** `./gradlew :composeApp:assembleDebug` успешен, все 167+ юнит-тестов зелёные.

---

## 8. Чек-лист приёмки Этапа 3

1. В локальном `.env` прописан `EXTERNAL_API_PROXY=http://musicuser:...@<IP prod-2-de>:8888`, бэкенд поднят через `docker compose up --build -d`.
2. В приложении запущена «Моя волна» — треки играют непрерывно один за другим, следующий трек подгружается бесшовно.
3. При нажатии «Не нравится» в волне трек сразу пропускается и больше не возвращается.
4. В `GET /api/v1/admin/recommendations/stats?days=7` и на `http://localhost:19090/metrics` (`reco_items_served_total`, `reco_outcomes_total`) отображаются реальные показы, дослушивания и скипы в разбивке по `bucket` и `provider`.
5. Создан совместный плейлист, в него добавлены треки, они доступны после перезапуска.
6. На экране плеера открывается синхронизированный текст песни из LRCLIB с подсветкой текущей строки.