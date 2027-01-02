# Music Player Backend

Бэкенд кроссплатформенного музыкального приложения на Go, PostgreSQL и
Prometheus. Реализованы задачи Этапа 1 из
[плана](docs/stage_1_backend_specification.md), серверная часть Этапа 2 из
[SPEC_STAGE_2.md](docs/SPEC_STAGE_2.md) и Этап 3 из
[stage_3_recommendations_telemetry_playlists_specification.md](docs/stage_3_recommendations_telemetry_playlists_specification.md);
контракт API описан в [api/openapi.yaml](api/openapi.yaml).
Подробное описание рекомендательной системы:
[docs/recommendation_system.md](docs/recommendation_system.md).

## Что реализовано

- stateless-авторизация: короткий HS256 JWT и непрозрачный refresh-токен в
  PostgreSQL с ротацией и отзывом предыдущего;
- закрытая регистрация по одноразовым инвайтам, первый пользователь получает
  роль `admin`, пароли хранятся как Argon2id PHC-хеши;
- идемпотентная синхронизация метаданных треков по `(provider, external_id)`
  без сохранения ссылок на аудиопотоки;
- реакции пользователей и атомарная пакетная загрузка событий прослушивания;
- профиль текущего пользователя (`GET /api/v1/me`) и избранное с источниками
  треков (`GET /api/v1/library/likes`) для KMP-клиента;
- собственный рекомендательный движок «Моя волна»: time decay, social
  Jaccard, co-occurrence, Deezer Public API, краудсорсинг `yt_related`,
  бакеты 40/30/20/10, cold start, anti-clump, impressions и admin-статистика;
- Stage 4 session wave: `GET /api/v1/wave/next` с интерактивной сессией,
  пулом кандидатов 50/30/20, ранжированием genre/artist/similarity,
  session-штрафами и бустами, сохраняемым профилем вкуса и жёсткими
  дизлайками треков/артистов;
- личные и совместные плейлисты с правами доступа, позициями и источниками
  треков;
- синхронизированные тексты LRCLIB с кэшем в PostgreSQL и опциональным
  `EXTERNAL_API_PROXY`;
- подробная админ-аналитика прослушиваний и рекомендаций, журнал событий,
  CSV-экспорт, редактируемые runtime-настройки движка рекомендаций и
  управление приглашениями;
- отдельная веб-админка `web-admin/` (React + TypeScript + Vite), раздаваемая
  Nginx в Compose на `http://localhost:18081/admin/` с проксированием `/api/`;
- серверный InnerTube-клиент YouTube Music: поиск `music_songs` (WEB_REMIX),
  резолв прогрессивного аудиопотока (ANDROID_VR с fallback на IOS, если
  YouTube отвечает на ANDROID_VR проверкой `LOGIN_REQUIRED`), in-memory кэш URL
  на 2 часа и один повторный резолв при 403/410 от googlevideo.com;
- потоковый релей аудио `GET /api/v1/stream/{videoId}` и
  `GET /api/v1/tracks/{id}/stream` с пробросом `Range`, ответами 200/206,
  отменой апстрима по контексту и авто-подбором `yt_music` источника для
  треков из Deezer/«Моей волны» (совпадение по длительности ±20 секунд);
- прокси обложек `GET /api/v1/covers?u=...` со строгим белым списком хостов
  (`*.ytimg.com`, `*.googleusercontent.com`, `*.ggpht.com`, `*.dzcdn.net`);
  обложки в поиске, рекомендациях, лайках и плейлистах переписываются на него;
- автоматические миграции Goose, встроенные в бинарник;
- healthchecks, JSON-логи, graceful shutdown и отдельный сервер `/metrics`;
- изолированный Prometheus registry, HTTP/DB/auth/music и `reco_*` метрики;
- multi-stage Dockerfile, Compose-стенд и интеграционные тесты.

## Стек

- Go 1.26.12+
- PostgreSQL 17, `pgx/v5`, `goose/v3`
- `chi/v5`
- `prometheus/client_golang`
- `golang-jwt/jwt/v5`, Argon2id (`golang.org/x/crypto`)
- Docker, Docker Compose

## Структура

```text
.
├── cmd/api/                    # Точка входа, сборка зависимостей, shutdown
├── internal/
│   ├── config/                 # ENV и валидация
│   ├── domain/                 # Модели, правила валидации, ошибки
│   ├── auth/                   # Argon2id, JWT, инвайты, refresh-ротация
│   ├── recommendation/         # Скоринг, бакеты, Deezer, impressions, статистика
│   ├── lyrics/                 # LRCLIB-клиент, proxy, кэш и сервис текстов
│   ├── youtube/                # InnerTube поиск, резолв аудио и кэш URL
│   ├── storage/postgres/       # Пул, мигратор, bootstrap, репозитории
│   ├── telemetry/              # Prometheus registry, коллекторы, middleware
│   ├── transport/http/         # chi-роутер, хендлеры, middleware
│   └── integration/            # Сквозные тесты API с PostgreSQL
├── migrations/                 # Встроенные SQL-миграции Goose
├── api/openapi.yaml            # OpenAPI 3.1
├── deploy/                     # Dockerfile и prometheus.yml
├── docker-compose.yml          # Стенд api + web-admin + postgres + prometheus + tests
├── docs/                       # План реализации
└── Makefile
```

## Переменные окружения

| Переменная | Обязательна | По умолчанию | Назначение |
| --- | :---: | --- | --- |
| `HTTP_ADDR` | нет | `:8080` | Публичный HTTP API |
| `METRICS_ADDR` | нет | `:9090` | Сервер `/metrics` |
| `DATABASE_URL` | **да** | — | DSN PostgreSQL |
| `JWT_SECRET` | **да** | — | Секрет HS256, минимум 32 символа |
| `JWT_ACCESS_TTL` | нет | `15m` | Время жизни access JWT |
| `JWT_REFRESH_TTL` | нет | `720h` | Время жизни refresh-токена |
| `LOG_LEVEL` | нет | `info` | `debug`, `info`, `warn`, `error` |
| `BOOTSTRAP_ADMIN_INVITE` | нет | — | Стартовый инвайт при пустой таблице `users` |
| `EXTERNAL_API_PROXY` | нет | — | HTTP/HTTPS proxy для Deezer и LRCLIB |
| `YOUTUBE_PROXY_URL` | нет | — | HTTP/HTTPS proxy для InnerTube и googlevideo.com (пусто — напрямую) |
| `RECO_DEEZER_ENABLED` | нет | `true` | Обогащение рекомендаций через Deezer |
| `RECO_CACHE_TTL_DAYS` | нет | `14` | TTL кэша графа рекомендаций |
| `RECO_DECAY_LAMBDA` | нет | `0.02` | Time decay профиля Stage 4 |
| `RECO_IMPRESSION_COOLDOWN_HOURS` | нет | `24` | Окно cooldown для недавно показанных рекомендаций |
| `RECO_SESSION_TTL` | нет | `12h` | TTL in-memory сессии волны |
| `RECO_PROFILE_REFRESH_INTERVAL` | нет | `1h` | Период фонового пересчёта профилей |
| `RECO_WAVE_POOL_SIZE` | нет | `200` | Размер пула кандидатов |
| `RECO_GENRE_WEIGHT` / `RECO_ARTIST_WEIGHT` / `RECO_SIMILARITY_WEIGHT` | нет | `0.4 / 0.3 / 0.3` | Веса ранжирования |
| `RECO_JITTER_FRACTION` | нет | `0.08` | Амплитуда jitter |

Пример значений находится в `.env.example`. Приложение не загружает `.env`
автоматически: переменные нужно экспортировать в окружение или передать через
Compose.

## Запуск через Docker Compose

Требуются Docker и Docker Compose. По умолчанию поднимаются PostgreSQL 17,
API, веб-админка и Prometheus:

```powershell
docker compose up --build -d
```

Доступные адреса по умолчанию:

- API — `http://localhost:18080`;
- веб-админка — `http://localhost:18081`;
- метрики — `http://localhost:19090/metrics`;
- Prometheus — `http://localhost:19091` (job `api`);
- PostgreSQL — `127.0.0.1:55433`.

В тестовом стенде задан bootstrap-инвайт `INV-BOOTSTRAP-TEST`. Данные
PostgreSQL хранятся в `tmpfs` и удаляются вместе с контейнерами. Логин, пароль
и JWT-секрет в Compose предназначены только для локальной проверки.

Остановка с удалением тестовых данных:

```powershell
docker compose --profile test down --volumes --remove-orphans
```

Порты можно переопределить через переменные `.env` или окружения:

```powershell
$env:HTTP_PORT = "28080"
$env:ADMIN_WEB_PORT = "28081"
$env:METRICS_PORT = "29090"
$env:PROMETHEUS_PORT = "29091"
$env:POSTGRES_PORT = "55434"
docker compose up --build -d
```

Внутри Compose Prometheus по-прежнему обращается к `api:9090`.

## Локальный запуск API

Нужны Go 1.26.12+ и доступный PostgreSQL 17. Для локальной БД из Compose:

```powershell
docker compose up -d postgres
```

Миграции применяются автоматически при старте API:

```powershell
$env:DATABASE_URL = "postgres://music:music@localhost:55433/music?sslmode=disable"
$env:JWT_SECRET = "replace-with-a-random-secret-of-at-least-32-characters"
$env:BOOTSTRAP_ADMIN_INVITE = "INV-BOOTSTRAP-TEST"
go run ./cmd/api
```

Без `DATABASE_URL` или корректного `JWT_SECRET` приложение завершается с
понятной ошибкой до запуска серверов.

## Тесты

Тесты есть у каждого пакета:

- unit-тесты конфигурации, домена, Argon2id/JWT, сервиса авторизации,
  телеметрии, middleware и всех HTTP-хендлеров;
- тесты жизненного цикла HTTP-серверов и graceful shutdown;
- тесты встроенных миграций;
- интеграционные тесты PostgreSQL-репозиториев на изолированных схемах;
- сквозные тесты всех эндпоинтов с реальными auth, storage, telemetry и
  роутером (`internal/integration`), включая `/me`, `/library/likes`, полный
  цикл `wave → events/reaction → stats/metrics → playlists → lyrics`.

Локальный запуск:

```powershell
go test -race ./...
go vet ./...
go build -o bin/api.exe ./cmd/api
```

Без `TEST_DATABASE_URL` PostgreSQL-интеграционные тесты корректно пропускаются.
Полный набор с PostgreSQL и изолированным Go-контейнером:

```powershell
docker compose --profile test up --abort-on-container-exit --exit-code-from tests tests
docker compose --profile test down --volumes --remove-orphans
```

Или одной командой `make test-docker` (требуется `make`). Проверка OpenAPI:

```powershell
npx @redocly/cli@latest lint api/openapi.yaml
```

## API и метрики

Эндпоинты:

| Метод и путь | Доступ | Назначение |
| --- | --- | --- |
| `GET /health/live` | без auth | Проверка процесса |
| `GET /health/ready` | без auth | `Ping` PostgreSQL с таймаутом 1s |
| `POST /api/v1/auth/register` | инвайт в теле | Регистрация |
| `POST /api/v1/auth/login` | логин/пароль | Вход |
| `POST /api/v1/auth/refresh` | refresh-токен | Ротация пары токенов |
| `POST /api/v1/invites` | Bearer, `admin` | Создание инвайта |
| `GET /api/v1/admin/overview?days=30` | Bearer, `admin` | Сводка прослушиваний, daily/hourly-разбивка, типы событий, топ треков и артистов |
| `GET /api/v1/admin/listening/events?days=30&limit=25&offset=0` | Bearer, `admin` | Журнал событий прослушивания с фильтрами и поиском |
| `GET /api/v1/admin/listening/export?days=30&format=csv` | Bearer, `admin` | CSV-выгрузка событий прослушивания |
| `GET /api/v1/admin/invites?limit=20&offset=0` | Bearer, `admin` | Список приглашений со статусами и пагинацией |
| `POST /api/v1/tracks/resolve-sync` | Bearer | Идемпотентный resolve трека |
| `PUT /api/v1/tracks/{id}/reaction` | Bearer | Лайк, дизлайк или удаление реакции |
| `POST /api/v1/events` | Bearer | Пакетная загрузка событий, включая `soft_skip` и `dislike` |
| `POST /api/v1/dislikes/artist/{artist_id}` | Bearer | Пожизненный бан артиста |
| `GET /api/v1/me` | Bearer | Профиль текущего пользователя |
| `GET /api/v1/library/likes` | Bearer | Лайкнутые треки с пагинацией и источниками |
| `GET /api/v1/recommendations/wave` | Bearer | Персональная пачка «Моей волны» |
| `GET /api/v1/wave/next?session_id=...` | Bearer | Stage 4 пачка волны в рамках сессии |
| `POST /api/v1/tracks/{id}/related` | Bearer | Приём краудсорсинговых relatedItems (30 запросов/мин на пользователя) |
| `GET /api/v1/admin/recommendations/stats?days=30` | Bearer, `admin` | Подробные метрики качества рекомендаций |
| `GET/PUT /api/v1/admin/recommendations/settings` | Bearer, `admin` | Чтение и изменение runtime-настроек рекомендаций |
| `GET /api/v1/admin/recommendations/export?days=30&format=csv` | Bearer, `admin` | CSV-выгрузка показов и исходов рекомендаций |
| `GET/POST /api/v1/playlists` | Bearer | Свои и доступные совместные плейлисты |
| `GET/PATCH/DELETE /api/v1/playlists/{id}` | Bearer | Детали, изменение и удаление плейлиста |
| `POST /api/v1/playlists/{id}/tracks` | Bearer | Добавление трека в плейлист |
| `DELETE /api/v1/playlists/{id}/tracks/{trackId}` | Bearer | Удаление трека из плейлиста |
| `GET /api/v1/tracks/{id}/lyrics` | Bearer | Текст песни с кэшем LRCLIB |
| `GET /api/v1/search?q=...` | Bearer | Поиск треков в YouTube Music через бэкенд |
| `GET /api/v1/stream/{videoId}` | Bearer | Потоковый релей аудио по video id (Range/206) |
| `GET /api/v1/tracks/{id}/stream` | Bearer | Релей аудио по UUID трека с авто-подбором источника |
| `GET /api/v1/covers?u=<url>` | Bearer | Прокси обложек с белым списком хостов |

Ошибки возвращаются в формате
`{"error":{"code":"...","message":"..."}}`; полный перечень кодов и схем — в
`api/openapi.yaml`.

- `POST /api/v1/events` принимает `soft_skip` наряду с остальными типами
  событий; `dislike` синхронно добавляет трек (`track_id`, `song_key`,
  `external_id`) в `user_dislikes`, а три разных дизлайка одного артиста
  включают пожизненный бан артиста.
- `POST /api/v1/dislikes/artist/{artist_id}` доступен любому авторизованному
  пользователю и идемпотентно добавляет явный бан артиста.
- `POST /api/v1/tracks/{id}/related` доступен любому авторизованному
  пользователю; лимит — 30 запросов в минуту на пользователя, при превышении
  возвращается `429 RATE_LIMITED` с заголовком `Retry-After`.
- `RECO_IMPRESSION_COOLDOWN_HOURS` задаёт окно исключения недавно показанных
  рекомендаций (по умолчанию 24 часа), `RECO_SESSION_TTL` — TTL live-сессии
  (по умолчанию 12 часов).

### Админка

- `GET /api/v1/admin/overview?days=30` — агрегаты за `days` календарных
  UTC-дней, включая сегодня: пользователи, события, `completion_rate`,
  `skip_rate`, оценка минут прослушивания по `duration_sec * listen_percent`,
  дневная и почасовая разбивка (включая пустые интервалы), все типы событий,
  до 10 популярных треков и до 10 артистов. `days` — целое 1..365 (по
  умолчанию 30).
- `GET /api/v1/admin/listening/events?days=30&limit=25&offset=0&event_type=&search=`
  — страница сырых событий прослушивания: `limit` 1..100, `offset >= 0`,
  `event_type` — один из типов событий, `search` до 100 символов ищет по
  логину, артисту и названию трека.
- `GET /api/v1/admin/listening/export?days=30&format=csv` — потоковая CSV-выгрузка
  событий прослушивания за период (новые сначала).
- `GET /api/v1/admin/invites?limit=20&offset=0` — приглашения по убыванию
  `created_at` и `code`; статус `used`, `expired` (`expires_at <= now`) или
  `active`. `limit` — 1..100, `offset` — от 0.
- `GET /api/v1/admin/recommendations/stats?days=30` — сводка по показам и
  исходам, дневная динамика, разрезы `source_bucket`/`graph_provider` и
  топ-10 рекомендуемых треков (сохраняется совместимое поле `groups`).
- `GET /api/v1/admin/recommendations/settings` и `PUT` с полным JSON-объектом
  параметров — чтение и изменение весов bucket'ов, `decay_lambda`,
  горизонта профиля, временных окон, штрафа за пропуски, cold start и
  anti-clump. Настройки хранятся в таблице `recommendation_settings` и
  применяются к последующим выдачам «Моей волны».
- `GET /api/v1/admin/recommendations/export?days=30&format=csv` — потоковая
  CSV-выгрузка показов рекомендаций с агрегированными исходами по каждому
  показу.

Все перечисленные эндпоинты требуют Bearer-токен роли `admin` (401 без токена,
403 для `user`, 400 при неверных query-параметрах или теле запроса).

### Веб-админка

Отдельная SPA-панель находится в [`../web-admin`](../web-admin/README.md):
React 19, TypeScript, Vite 8. В Compose она поднимается сервисом `web-admin`
на `http://localhost:18081/admin/` (корень перенаправляет на `/admin/`); в
production внешний Nginx проксирует `<домен>/admin/` на этот сервис. Nginx
раздаёт статику из `/admin/` и проксирует `/api/` и `/health/` на `api:8080`,
поэтому CORS не требуется. Для разработки:

```powershell
cd ..\web-admin
npm ci
npm run dev
```

Vite проксирует API на `http://127.0.0.1:18080` (переопределяется
`VITE_PROXY_TARGET`), а dev-сервер открывается на
`http://localhost:5173/admin/`. Проверки панели: `npm run typecheck`, `npm test`,
`npm run build`. Подробности — в `web-admin/README.md`.

На отдельном порту `METRICS_ADDR` доступны `http_requests_total`,
`http_request_duration_seconds`, `http_requests_in_flight`, `db_pool_conns`,
`auth_attempts_total`, `music_events_ingested_total` и стандартные Go/process
метрики. Для рекомендаций добавлены `reco_wave_requests_total`,
`reco_wave_generation_duration_seconds`, `reco_items_served_total`,
`reco_outcomes_total`, `reco_related_ingested_total`,
`reco_external_api_requests_total`, `reco_cache_events_total`, а также
`stream_active_connections`, `stream_bytes_proxied_total` и
`youtube_resolve_errors_total`.

## Makefile

| Цель | Действие |
| --- | --- |
| `make up` | Собрать и запустить полный Compose-стенд |
| `make down` | Остановить все сервисы, включая тестовый профиль, удалить тома |
| `make test` | `go test ./...` |
| `make test-docker` | Полный прогон тестов с PostgreSQL и очистка стенда |
| `make lint` / `make vet` | `go vet ./...` |
| `make migrate-status` | Показать применённые миграции Goose в Compose |
| `make build` | Собрать `bin/api` |
| `make fmt` | `go fmt ./...` |
