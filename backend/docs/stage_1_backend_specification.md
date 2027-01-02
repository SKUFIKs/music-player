# SPEC_STAGE_1: Базовый бэкенд музыкального сервиса (Go + PostgreSQL + Prometheus + Docker)

Этот документ описывает требования и пошаговый план реализации **Этапа 1** бэкенда для кроссплатформенного музыкального приложения (клиент — Kotlin Multiplatform, парсинг аудиопотоков выполняется на стороне клиента).

Документ предназначен для последовательного выполнения задач через OpenCode.

---

## 1. Архитектурные правила (обязательны к соблюдению)

1. **Полный stateless.** Никаких сессий, кэшей и очередей в оперативной памяти процесса Go. Авторизация строится на коротком JWT (`access_token`) + `refresh_token`, хранящемся в PostgreSQL.
2. **UUIDv7 для первичных ключей.** Все `UUID` генерируются на стороне приложения в формате UUIDv7 (`github.com/google/uuid` -> `uuid.NewV7()`).
3. **Разделение портов.**
   * Публичный HTTP API и healthchecks: `:8080` (`HTTP_ADDR`).
   * Внутренний сервер метрик Prometheus (`/metrics`): `:9090` (`METRICS_ADDR`).
4. **Подключение к БД только через `DATABASE_URL`.** Никаких захардкоженных хостов или кредов.
5. **Разделение метаданных и потоков.** В базу **никогда** не сохраняются временные прямые ссылки на аудиопотоки (`.m4a`/`.opus`). Хранятся только метаданные трека и стабильные идентификаторы источников (`provider` + `external_id`).
6. **Контракт-ориентированность.** Все реализованные эндпоинты должны быть описаны в `api/openapi.yaml` (OpenAPI 3.1).

---

## 2. Стек технологий

* **Язык:** Go 1.24+
* **HTTP-роутер:** `github.com/go-chi/chi/v5`
* **База данных:** PostgreSQL 17, драйвер `github.com/jackc/pgx/v5` (`pgxpool`)
* **Миграции:** `github.com/pressly/goose/v3` (встроенные в бинарник через `embed.FS`)
* **Логирование:** стандартный `log/slog` (JSON в `stdout`)
* **Метрики:** `github.com/prometheus/client_golang` (отдельный `prometheus.NewRegistry()`)
* **Безопасность:** `golang.org/x/crypto/argon2` (Argon2id) + `github.com/golang-jwt/jwt/v5`
* **Контейнеризация:** Multi-stage Docker (`golang:1.24-alpine` -> `gcr.io/distroless/static-debian12:nonroot`)

---

## 3. Структура репозитория

```text
backend/
├── cmd/api/main.go               # Точка входа, инициализация зависимостей, graceful shutdown
├── api/openapi.yaml              # OpenAPI 3.1 спецификация для KMP-клиента
├── migrations/
│   ├── embed.go                  # //go:embed *.sql
│   └── 00001_init_schema.sql     # Базовая схема PostgreSQL
├── internal/
│   ├── config/                   # Загрузка и валидация ENV
│   ├── domain/                   # Доменные структуры и ошибки
│   ├── storage/postgres/         # pgxpool, мигратор, репозитории
│   ├── telemetry/                # Prometheus registry, HTTP/DB/бизнес-метрики
│   ├── auth/                     # Argon2id, JWT, логика инвайтов и refresh-токенов
│   └── transport/http/           # Хендлеры, middleware (logging, metrics, auth, recover)
├── deploy/
│   ├── Dockerfile                # Multi-stage сборка
│   └── prometheus.yml            # Локальный конфиг скрейпинга
├── docker-compose.yml            # Локальный стенд: api + postgres + prometheus
└── Makefile                      # up, down, test, lint, migrate-status
```

---

## 4. Переменные окружения (ENV)

| Переменная | Обязательная | По умолчанию | Описание |
| :--- | :---: | :--- | :--- |
| `HTTP_ADDR` | Нет | `:8080` | Адрес публичного API |
| `METRICS_ADDR` | Нет | `:9090` | Адрес сервера `/metrics` |
| `DATABASE_URL` | **Да** | — | DSN для PostgreSQL (`postgres://...`) |
| `JWT_SECRET` | **Да** | — | Секрет для подписи HS256 (минимум 32 символа) |
| `JWT_ACCESS_TTL` | Нет | `15m` | Время жизни access JWT |
| `JWT_REFRESH_TTL` | Нет | `720h` | Время жизни refresh-токена (30 дней) |
| `LOG_LEVEL` | Нет | `info` | Уровень логирования (`debug`, `info`, `warn`, `error`) |
| `BOOTSTRAP_ADMIN_INVITE` | Нет | — | Стартовый инвайт-код, создаваемый при пустой таблице `users` |

---

## 5. Схема базы данных (`migrations/00001_init_schema.sql`)

```sql
-- +goose Up

-- 1. Пользователи и закрытая регистрация по инвайтам
CREATE TABLE users (
    id            UUID PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role          TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('admin', 'user')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE invite_codes (
    code       TEXT PRIMARY KEY,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    used_by    UUID REFERENCES users(id) ON DELETE SET NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE refresh_tokens (
    id          UUID PRIMARY KEY,
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash  TEXT NOT NULL UNIQUE,
    device_name TEXT NOT NULL DEFAULT 'unknown',
    expires_at  TIMESTAMPTZ NOT NULL,
    revoked_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_refresh_tokens_user_id ON refresh_tokens(user_id);

-- 2. Канонический каталог треков и краудсорсинг источников
CREATE TABLE tracks (
    id           UUID PRIMARY KEY,
    artist       TEXT NOT NULL,
    title        TEXT NOT NULL,
    album        TEXT NOT NULL DEFAULT '',
    duration_sec INT NOT NULL CHECK (duration_sec > 0),
    cover_url    TEXT NOT NULL DEFAULT '',
    tags         JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_tracks_artist_title ON tracks (lower(artist), lower(title));
CREATE INDEX idx_tracks_tags_gin ON tracks USING GIN (tags);

CREATE TABLE track_sources (
    id                   UUID PRIMARY KEY,
    track_id             UUID NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    provider             TEXT NOT NULL CHECK (provider IN ('yt_music', 'soundcloud')),
    external_id          TEXT NOT NULL,
    is_verified          BOOLEAN NOT NULL DEFAULT false,
    broken_reports_count INT NOT NULL DEFAULT 0,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (provider, external_id)
);
CREATE INDEX idx_track_sources_track_id ON track_sources(track_id);

-- 3. Плейлисты (личные и совместные)
CREATE TABLE playlists (
    id               UUID PRIMARY KEY,
    owner_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title            TEXT NOT NULL,
    is_collaborative BOOLEAN NOT NULL DEFAULT false,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE playlist_tracks (
    playlist_id UUID NOT NULL REFERENCES playlists(id) ON DELETE CASCADE,
    track_id    UUID NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    added_by    UUID REFERENCES users(id) ON DELETE SET NULL,
    position    INT NOT NULL,
    added_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (playlist_id, track_id)
);

-- 4. Реакции (лайк/дизлайк) и лог событий для рекомендаций
CREATE TABLE user_track_reactions (
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    track_id   UUID NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    reaction   SMALLINT NOT NULL CHECK (reaction IN (-1, 1)),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, track_id)
);

CREATE TABLE listening_events (
    id             BIGSERIAL PRIMARY KEY,
    user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    track_id       UUID NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    event_type     TEXT NOT NULL CHECK (event_type IN ('play_complete', 'skip', 'repeat', 'like', 'dislike')),
    listen_percent SMALLINT NOT NULL DEFAULT 0 CHECK (listen_percent BETWEEN 0 AND 100),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_listening_events_user_time ON listening_events(user_id, created_at DESC);
CREATE INDEX idx_listening_events_track_time ON listening_events(track_id, created_at DESC);

-- 5. Кэш графа похожести (Last.fm / внешний API)
CREATE TABLE similar_tracks_cache (
    source_track_id UUID NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    target_artist   TEXT NOT NULL,
    target_title    TEXT NOT NULL,
    match_score     REAL NOT NULL,
    provider        TEXT NOT NULL DEFAULT 'lastfm',
    fetched_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (source_track_id, target_artist, target_title, provider)
);

-- +goose Down
DROP TABLE IF EXISTS similar_tracks_cache;
DROP TABLE IF EXISTS listening_events;
DROP TABLE IF EXISTS user_track_reactions;
DROP TABLE IF EXISTS playlist_tracks;
DROP TABLE IF EXISTS playlists;
DROP TABLE IF EXISTS track_sources;
DROP TABLE IF EXISTS tracks;
DROP TABLE IF EXISTS refresh_tokens;
DROP TABLE IF EXISTS invite_codes;
DROP TABLE IF EXISTS users;
```

---

## 6. Контракты API (Этап 1)

Общий формат ошибок для всех эндпоинтов:
```json
{
  "error": {
    "code": "INVALID_INVITE",
    "message": "Invite code is invalid or expired"
  }
}
```

### 6.1 Healthchecks (порт `:8080`, без авторизации)
* `GET /health/live` -> `200 OK` `{"status": "ok"}`
* `GET /health/ready` -> `pool.Ping(ctx)` (таймаут 1s) -> `200 OK` или `503 Service Unavailable`

### 6.2 Авторизация (порт `:8080`)
* **`POST /api/v1/auth/register`**
  * Request: `{"username": "alex", "password": "secret", "invite_code": "INV-123", "device_name": "Pixel 8"}`
  * Логика: проверка инвайта, хеширование пароля Argon2id, в одной транзакции создание пользователя и пометка инвайта использованным. Если это первый пользователь в БД — назначается роль `admin`.
  * Response `201 Created`: `{"user": {"id": "...", "username": "alex", "role": "admin"}, "access_token": "...", "refresh_token": "..."}`
* **`POST /api/v1/auth/login`**
  * Request: `{"username": "alex", "password": "secret", "device_name": "Pixel 8"}`
  * Response `200 OK`: `{"user": {...}, "access_token": "...", "refresh_token": "..."}`
* **`POST /api/v1/auth/refresh`**
  * Request: `{"refresh_token": "..."}`
  * Логика: проверка хеша токена в БД, отзыв старого токена, выпуск новой пары (ротация).
  * Response `200 OK`: `{"access_token": "...", "refresh_token": "..."}`
* **`POST /api/v1/invites`** *(требует `Bearer` JWT + роль `admin`)*
  * Request: `{"expires_in_hours": 72}`
  * Response `201 Created`: `{"code": "...", "expires_at": "2026-12-28T12:00:00Z"}`

### 6.3 Треки, реакции и события *(требуют `Bearer` JWT)*
* **`POST /api/v1/tracks/resolve-sync`**
  * Назначение: клиент присылает найденный трек, сервер делает идемпотентный upsert по `(provider, external_id)` и возвращает канонический `track_id`.
  * Request:
    ```json
    {
      "provider": "yt_music",
      "external_id": "dQw4w9WgXcQ",
      "artist": "Rick Astley",
      "title": "Never Gonna Give You Up",
      "album": "Whenever You Need Somebody",
      "duration_sec": 213,
      "cover_url": "https://..."
    }
    ```
  * Response `200 OK`: `{"track_id": "uuid", "created": true}`
* **`PUT /api/v1/tracks/{id}/reaction`**
  * Request: `{"reaction": 1}` (`1` — лайк, `-1` — дизлайк, `0` — снять реакцию).
  * Response `204 No Content`
* **`POST /api/v1/events`**
  * Назначение: пакетная отправка событий прослушивания (поддержка офлайн-буфера клиента).
  * Request:
    ```json
    {
      "events": [
        {
          "track_id": "uuid",
          "event_type": "play_complete",
          "listen_percent": 95,
          "occurred_at": "2026-12-25T10:00:00Z"
        }
      ]
    }
    ```
  * Response `202 Accepted`: `{"ingested": 1}`

---

## 7. Метрики Prometheus (порт `:9090`, `/metrics`)

Все метрики регистрируются в изолированном `prometheus.NewRegistry()` вместе со стандартными `collectors.NewGoCollector()` и `collectors.NewProcessCollector(...)`.

| Метрика | Тип | Лейблы | Примечание |
| :--- | :--- | :--- | :--- |
| `http_requests_total` | Counter | `method`, `route`, `status` | `route` брать строго из `chi.RouteContext(r.Context()).RoutePattern()` |
| `http_request_duration_seconds` | Histogram | `method`, `route` | Стандартные бакеты `DefBuckets` |
| `http_requests_in_flight` | Gauge | — | Текущее число активных запросов |
| `db_pool_conns` | Gauge | `state` | `acquired`, `idle`, `total`, `max` из `pgxpool.Stat()` |
| `auth_attempts_total` | Counter | `action`, `result` | `action`: `login`/`register`/`refresh`, `result`: `success`/`failure` |
| `music_events_ingested_total` | Counter | `event_type` | Инкрементируется при приёме батча в `/api/v1/events` |

---

## 8. План выполнения задач для OpenCode

Выполнять последовательно (задачи **1.3** и **1.4** можно запускать параллельно после **1.2**).

### Задача 1.1 — Каркас, конфиг и Graceful Shutdown
- [ ] Инициализировать `go.mod` и создать структуру директорий.
- [ ] Реализовать `internal/config` с валидацией обязательных ENV.
- [ ] Настроить `log/slog` (JSON) и корректную остановку обоих HTTP-серверов по `SIGINT`/`SIGTERM` (таймаут 10s).
- **Критерий готовности:** `go build ./cmd/api` успешен; при отсутствии `DATABASE_URL` приложение завершается с понятной ошибкой.

### Задача 1.2 — PostgreSQL, миграции Goose и слой Storage
- [ ] Создать `migrations/00001_init_schema.sql` и `migrations/embed.go`.
- [ ] Настроить `pgxpool` и автоматический запуск миграций при старте.
- [ ] Реализовать сидирование `BOOTSTRAP_ADMIN_INVITE`, если таблица `users` пуста.
- **Критерий готовности:** миграции чисто накатываются и откатываются на PostgreSQL 17.

### Задача 1.3 — Observability (Prometheus + Healthchecks)
- [ ] Реализовать `internal/telemetry` и HTTP-middleware для сбора метрик.
- [ ] Добавить сборщик метрик `pgxpool.Stat()`.
- [ ] Поднять `/metrics` на `:9090` и `/health/live`, `/health/ready` на `:8080`.
- **Критерий готовности:** `curl localhost:9090/metrics` отдаёт все кастомные метрики; при падении БД `/health/ready` возвращает `503`.

### Задача 1.4 — Авторизация по инвайтам
- [ ] Реализовать Argon2id, выпуск/валидацию JWT, ротацию refresh-токенов и auth-middleware.
- [ ] Реализовать хендлеры `/api/v1/auth/register`, `/login`, `/refresh`, `/api/v1/invites`.
- **Критерий готовности:** тесты покрывают успешный цикл, повторное использование инвайта (`400`/`409`) и ротацию токенов.

### Задача 1.5 — Треки, реакции, события и OpenAPI
- [ ] Реализовать `/api/v1/tracks/resolve-sync`, `/api/v1/tracks/{id}/reaction`, `/api/v1/events`.
- [ ] Написать полную спецификацию `api/openapi.yaml`.
- **Критерий готовности:** проходят интеграционные тесты на все ручки; `openapi.yaml` валиден.

### Задача 1.6 — Docker, Compose и Makefile
- [ ] Написать multi-stage `deploy/Dockerfile` и `deploy/prometheus.yml`.
- [ ] Написать `docker-compose.yml` (`postgres`, `api`, `prometheus`).
- [ ] Добавить `Makefile` (`up`, `down`, `test`, `lint`, `migrate-status`).
- **Критерий готовности:** `make up` поднимает стек с нуля; в Prometheus (`localhost:9091`) таргет `api` в статусе `UP`.