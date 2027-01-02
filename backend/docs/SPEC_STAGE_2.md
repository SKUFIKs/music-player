# SPEC_STAGE_2: KMP-клиент (Android) + аудио-спайк + синхронизация с бэкендом

Этот документ описывает требования и план реализации **Этапа 2**: подготовку окружения, добавление 2 ручек чтения на Go-бэкенд и создание кроссплатформенного клиента на **Kotlin Multiplatform (Compose Multiplatform)** с фокусом на **Android-таргет** (архитектура сразу закладывается с общим `jvmSharedMain`, чтобы позже подключить Desktop без переписывания парсера и сети).

---

## 0. Подготовка окружения (Windows / PowerShell)

Перед запуском сборки Gradle необходимо установить JDK 17 и Android SDK. Минимальный набор без лишнего ПО через `winget`:

```powershell
# 1. Установка Temurin JDK 17
winget install --id EclipseAdoptium.Temurin.17.JDK -e

# 2. Установка Android Studio (проще всего для первичной настройки SDK и эмулятора)
winget install --id Google.AndroidStudio -e
```

**Минимальные компоненты Android SDK** (через Android Studio -> *SDK Manager* или `sdkmanager`):
* Android SDK Platform 35 (`platforms;android-35`)
* Android SDK Build-Tools 35.0.0 (`build-tools;35.0.0`)
* Android SDK Platform-Tools (`platform-tools`, содержит `adb`)

**Переменные окружения** (проверить в новом окне PowerShell):
```powershell
$env:JAVA_HOME    # например: C:\Program Files\Eclipse Adoptium\jdk-17...
$env:ANDROID_HOME # например: C:\Users\<USER>\AppData\Local\Android\Sdk
java -version     # должна быть 17.x
adb version       # должна вывести версию Android Debug Bridge
```

---

## 1. Дополнение бэкенда (`backend/`)

Чтобы клиент мог проверять сессию при старте и отображать экран «Избранное», добавляем два защищённых эндпоинта (и обновляем `backend/api/openapi.yaml`):

### 1.1 `GET /api/v1/me` *(требует `Bearer` JWT)*
* **Response `200 OK`:**
  ```json
  {
    "id": "uuid",
    "username": "alex",
    "role": "admin",
    "created_at": "2026-12-26T10:00:00Z"
  }
  ```

### 1.2 `GET /api/v1/library/likes?limit=50&offset=0` *(требует `Bearer` JWT)*
* Возвращает треки с `reaction = 1` для текущего пользователя, отсортированные по `updated_at DESC`, вместе с привязанными `track_sources` (чтобы клиент мог сразу проиграть трек без повторного поиска).
* **Response `200 OK`:**
  ```json
  {
    "items": [
      {
        "track_id": "uuid",
        "artist": "Rick Astley",
        "title": "Never Gonna Give You Up",
        "album": "Whenever You Need Somebody",
        "duration_sec": 213,
        "cover_url": "https://...",
        "liked_at": "2026-12-26T10:05:00Z",
        "sources": [
          {
            "provider": "yt_music",
            "external_id": "dQw4w9WgXcQ"
          }
        ]
      }
    ],
    "total": 1,
    "limit": 50,
    "offset": 0
  }
  ```

### 1.3 Локальный `.env.example`
Добавить `backend/.env.example` с переопределяемыми портами (`HTTP_PORT=18080`, `METRICS_PORT=19090`, `PROMETHEUS_PORT=19091`, `POSTGRES_PORT=55433`), чтобы `docker compose up` не конфликтовал с локальным портом `8080`.

---

## 2. Стек и архитектура KMP-клиента (`client/`)

### 2.1 Стек
* **Kotlin:** 2.1+ (Gradle Kotlin DSL)
* **UI:** Compose Multiplatform (Material 3)
* **DI:** Koin 4.x (`koin-core`, `koin-compose`, `koin-android`)
* **Сеть (API):** Ktor Client 3.x (`ktor-client-okhttp`, `ktor-client-content-negotiation`, `kotlinx-serialization-json`)
* **Локальное хранилище:** SQLDelight 2.x (офлайн-очередь событий `listening_events` + локальный кэш лайков) + `multiplatform-settings` (токены, URL сервера, настройки прокси)
* **Парсинг аудио (`jvmSharedMain`):** `NewPipeExtractor` + кастомный `Downloader` на базе `OkHttp` (поддержка HTTP/SOCKS5 прокси)
* **Воспроизведение (`androidMain`):** `AndroidX Media3` (`media3-exoplayer`, `media3-session`, `media3-datasource-okhttp`)
* **Обложки:** Coil 3 (`coil-compose`, `coil-network-ktor3`)

### 2.2 Структура проекта (`client/`)

```text
client/
├── build.gradle.kts
├── settings.gradle.kts
├── gradle/libs.versions.toml
└── composeApp/
    ├── build.gradle.kts
    └── src/
        ├── commonMain/
        │   ├── kotlin/app/music/
        │   │   ├── domain/          # Track, TrackSource, PlaybackState, ProxyConfig, ListeningEvent
        │   │   ├── data/
        │   │   │   ├── api/         # Ktor API-клиент по openapi.yaml + авто-рефреш JWT
        │   │   │   ├── local/       # SQLDelight (очередь событий), Settings (токены/прокси)
        │   │   │   └── sync/        # Синхронизатор событий и resolve-sync
        │   │   ├── player/          # expect/interface AudioPlayerController + трекер событий
        │   │   ├── extractor/       # interface AudioSourceProvider
        │   │   └── ui/              # Compose-экраны: Auth, Search, Favorites, Player, MiniPlayer
        │   └── sqldelight/          # Схема локальной БД (PendingEvent.sq)
        ├── jvmSharedMain/           # Общий код для Android и будущего Desktop
        │   └── kotlin/app/music/
        │       └── extractor/       # NewPipeAudioSourceProvider + OkHttpDownloader (с прокси)
        └── androidMain/
            ├── AndroidManifest.xml  # FOREGROUND_SERVICE_MEDIA_PLAYBACK, INTERNET
            ├── res/xml/network_security_config.xml  # Разрешить HTTP в debug для 10.0.2.2 / LAN
            └── kotlin/app/music/
                ├── MainActivity.kt
                ├── MusicApplication.kt
                └── player/          # PlaybackService (MediaSessionService) + AndroidAudioPlayerController
```

---

## 3. Ключевые технические требования

### 3.1 Парсер и прокси (`AudioSourceProvider`)
1. Все запросы `NewPipeExtractor` и `ExoPlayer` к YouTube должны проходить через единый `OkHttpClient`, который пересобирается при изменении `ProxyConfig`:
   * `ProxyType.NONE` — прямое соединение.
   * `ProxyType.HTTP` / `ProxyType.SOCKS5` — хост, порт, опционально логин/пароль.
2. Поиск выполняется строго по фильтру **YouTube Music — Songs** (`music_songs`), чтобы отсечь видеоклипы и перезаливы.
3. Прямая ссылка на аудиопоток (`m4a`/`opus`, приоритет на максимальный битрейт `opus`/`m4a`) резолвится **непосредственно перед запуском воспроизведения** и никогда не сохраняется в БД.

### 3.2 Фоновое воспроизведение (`androidMain`)
1. `PlaybackService` наследуется от `MediaSessionService`, использует `ExoPlayer` с `OkHttpDataSource.Factory` (чтобы воспроизведение тоже шло через настроенный прокси).
2. Настроены:
   * `AudioAttributes` (`USAGE_MEDIA`, `CONTENT_TYPE_MUSIC`) и `handleAudioFocus = true` (автопауза при звонке/отключении наушников `setHandleAudioBecomingNoisy(true)`).
   * Уведомление в шторке с обложкой и кнопками Play/Pause, Next, Previous.
   * Обработка аппаратных кнопок Bluetooth-гарнитуры.

### 3.3 Синхронизация и трекинг событий
1. При запуске трека из поиска клиент в фоне вызывает `POST /api/v1/tracks/resolve-sync` и сохраняет полученный канонический `track_id`.
2. **Трекер прослушивания** генерирует события в локальную таблицу SQLDelight `pending_events`:
   * `play_complete` — когда прослушано $\ge 80\%$ длительности трека (не более 1 раза за воспроизведение).
   * `skip` — когда пользователь переключил трек, прослушав от 1 до 15 секунд.
   * `repeat` — когда трек перезапущен с начала после завершения.
3. **Фоновая отправка:** при появлении сети или накоплении батча (например, каждые 30 сек / при смене трека) клиент отправляет накопленные события в `POST /api/v1/events` и удаляет их из SQLDelight только после `202 Accepted`.
4. **Авто-рефреш JWT:** Ktor-плагин `Auth` (или кастомный перехватчик) при получении `401` вызывает `POST /api/v1/auth/refresh`, сохраняет новую пару токенов и повторяет исходный запрос. Если refresh протух — переводит пользователя на экран входа.

### 3.4 Минимальный UI (4 экрана)
1. **Auth / Settings:** ввод URL сервера (по умолчанию `http://10.0.2.2:18080` в debug), кнопка настройки прокси (тип, хост, порт), переключение Вход / Регистрация (с полем `invite_code`).
2. **Search:** строка поиска + список треков (обложка, название, артист, длительность). Клик запускает воспроизведение.
3. **Favorites:** список лайкнутых треков из `GET /api/v1/library/likes` с pull-to-refresh.
4. **Player + MiniPlayer:** постоянная полоса мини-плеера внизу над навигацией; по клику открывается полноэкранный плеер (обложка, прогресс-бар с перемоткой, Play/Pause, Prev/Next, кнопки Like / Dislike).

---

## 4. Декомпозиция задач для OpenCode (Этап 2)

Задачи можно распараллелить между агентами: `backend-read` идёт полностью независимо; `extractor`, `network-sync` и `player-engine` можно запускать параллельно сразу после `kmp-core`.

### Агент 1: `backend-read`
* [ ] Реализовать `GET /api/v1/me` и `GET /api/v1/library/likes` в Go-бэкенде.
* [ ] Обновить `backend/api/openapi.yaml` и добавить интеграционные тесты.
* [ ] Добавить `backend/.env.example` с переопределёнными портами.
* **Критерий готовности:** `go test -race ./...` зелёный, OpenAPI валиден.

### Агент 2: `kmp-core`
* [ ] Инициализировать Gradle-проект `client/` (KMP + Compose Multiplatform, Android target + `jvmSharedMain`).
* [ ] Настроить `libs.versions.toml`, Koin DI, базовые доменные модели и навигацию между экранами.
* [ ] Настроить `network_security_config.xml` (cleartext HTTP только для `debug`).
* **Критерий готовности:** `./gradlew :composeApp:compileDebugKotlinAndroid` проходит без ошибок.

### Агент 3: `extractor`
* [ ] Реализовать `OkHttpDownloader` с динамическим переключением `ProxyConfig` (NONE / HTTP / SOCKS5).
* [ ] Реализовать `NewPipeAudioSourceProvider` в `jvmSharedMain`: поиск `music_songs` и резолв аудиопотока по `videoId`.
* [ ] Написать unit-тесты на сборку прокси-клиента и маппинг результатов.
* **Критерий готовности:** `./gradlew :composeApp:testDebugUnitTest` зелёный.

### Агент 4: `network-sync`
* [ ] Реализовать Ktor API-клиент для всех эндпоинтов из `openapi.yaml` (включая `me` и `library/likes`) с авто-рефрешем JWT.
* [ ] Настроить SQLDelight для `pending_events` и `multiplatform-settings` для токенов/URL/прокси.
* [ ] Реализовать `EventSyncManager` (пакетная отправка с ретраем).
* **Критерий готовности:** unit-тесты с `MockEngine` Ktor покрывают авто-рефреш `401` и сброс очереди событий.

### Агент 5: `player-engine`
* [ ] Реализовать `PlaybackService` (`MediaSessionService` + `ExoPlayer` + `OkHttpDataSource` с поддержкой прокси).
* [ ] Реализовать `AndroidAudioPlayerController` (управление очередью, `StateFlow<PlaybackState>`, авто-резолв URL перед стартом).
* [ ] Реализовать трекер `play_complete` ($\ge 80\%$) и `skip` ($1\text{–}15\text{s}$).
* **Критерий готовности:** компиляция `androidMain` + unit-тесты логики трекера событий.

### Агент 6: `ui-compose`
* [ ] Сверстать экраны Auth/Settings, Search, Favorites, Player и MiniPlayer в `commonMain`.
* [ ] Связать экраны с ViewModels/Koin, добавить обработку ошибок сети и индикаторы загрузки.
* **Критерий готовности:** `./gradlew :composeApp:assembleDebug` успешно собирает `.apk`.

---

## 5. Чек-лист приёмки Этапа 2 (на эмуляторе или реальном Android)

1. Поднят локальный бэкенд (`docker compose up -d` на порту `18080`).
2. Установлен `composeApp-debug.apk` (`adb install -r ...`).
3. Выполнена регистрация/вход на локальный бэкенд (при необходимости включён прокси в настройках).
4. Поиск находит треки из YouTube Music, клик запускает воспроизведение.
5. **Критическая проверка:** при блокировке экрана музыка продолжает играть; в шторке уведомлений работают Pause/Play и Next.
6. Нажатие Like сохраняет трек — после перезапуска приложения он отображается на вкладке «Избранное».
7. В таблице `listening_events` в PostgreSQL появляются записи `play_complete` / `skip`, а в Prometheus растёт счётчик `music_events_ingested_total`.