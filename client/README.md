# Music Player Client

Android-клиент музыкального плеера на Kotlin Multiplatform и Compose
Multiplatform. Общий код находится в `commonMain`, Android-реализация — в
`androidMain`. Поиск, обложки и аудиопоток полностью идут через HTTPS-API
бэкенда; прямых запросов к YouTube с устройства нет.

## Стек

- Kotlin 2.1.21, Gradle 8.8, Android Gradle Plugin 8.6.1
- Compose Multiplatform 1.8.1, Material 3, Coil 3 (OkHttp network fetcher)
- Koin 4.0.4, Ktor Client 3.1.3, kotlinx.serialization
- SQLDelight 2.1.0, multiplatform-settings 1.3.0
- OkHttp 4.12.0 (авторизованный клиент для ExoPlayer и Coil)
- AndroidX Media3 1.6.1

## Требования

- JDK 17 или новее (проверено на JDK 21);
- Android SDK Platform 35;
- Android SDK Build-Tools 35.0.0 и 34.0.0;
- Android SDK Platform-Tools.

Путь к SDK задаётся в `local.properties` (`sdk.dir=...`) или через
`ANDROID_HOME`. `local.properties` исключён из контроля версий.

## Сборка и тесты

PowerShell из каталога `client`:

```powershell
.\gradlew.bat :composeApp:compileDebugKotlinAndroid --no-daemon --console=plain
.\gradlew.bat :composeApp:testDebugUnitTest --no-daemon --console=plain
.\gradlew.bat :composeApp:assembleDebug --no-daemon --console=plain
```

APK: `composeApp/build/outputs/apk/debug/composeApp-debug.apk`.

На Windows с кириллическим путём к проекту `buildDirectory` автоматически
переводится на 8.3-алиас того же каталога, поэтому unit-тесты запускаются без
копирования проекта.

## Структура

```text
composeApp/src/
├── commonMain/kotlin/app/music/
│   ├── domain/       # Track, PlaybackState, ProxyConfig, репозитории, контроллер плеера
│   ├── navigation/   # Разделы нижней навигации
│   ├── di/           # Корневой Koin-модуль
│   ├── data/
│   │   ├── api/      # Ktor-клиент OpenAPI, DTO, авто-рефреш JWT
│   │   ├── local/    # SQLDelight-адаптеры, настройки, токены и загрузки
│   │   ├── repository/
│   │   └── sync/     # EventSyncManager: батчи, ретраи, периодический flush
│   ├── extractor/    # AudioSourceProvider и BackendAudioSourceProvider (URL релея)
│   ├── player/       # Трекер событий и правила очереди
│   └── ui/           # AppViewModel, тема, экраны и компоненты
├── commonMain/sqldelight/app/music/db/
│   ├── PendingEvent.sq
│   ├── CachedLikes.sq
│   └── DownloadedTrack.sq
├── androidMain/kotlin/app/music/
│   ├── data/         # AndroidSqliteDriver, Settings, AuthorizedHttpClient, Koin
│   ├── download/     # AndroidTrackDownloadManager и Koin-модуль загрузок
│   ├── player/       # PlaybackService, AndroidAudioPlayerController
│   ├── ui/           # Системная кнопка «Назад»
│   ├── MainActivity.kt
│   └── MusicApplication.kt
├── androidDebug/res/xml/network_security_config.xml
└── commonTest, androidUnitTest
```

## Реализованные возможности

- вход и регистрация по инвайту, проверка сессии через `GET /api/v1/me`;
- админка для роли `admin` (вкладка «Админка»): статистика прослушиваний за
  7/30/90 дней (активные слушатели, события, завершения, пропуски, повторы,
  оценка времени, новые и общие пользователи), график активности по дням,
  распределение типов событий, топ-10 треков, создание одноразового
  приглашения на 24/72/168/720 часов с копированием кода, история приглашений
  со статусами и пагинацией; для остальных пользователей вкладка скрыта;
- безопасное хранение токенов и пароля прокси: AES-256-GCM через Android
  Keystore, резервное копирование приложения отключено; смена origin сервера
  завершает сессию и останавливает воспроизведение; Authorization не
  отправляется на сторонние URL обложек;
- release-сборка поддерживает версию из `APP_VERSION_NAME`/`APP_VERSION_CODE`
  и подпись из `ANDROID_KEYSTORE_PATH`/`ANDROID_KEYSTORE_PASSWORD`/
  `ANDROID_KEY_ALIAS`/`ANDROID_KEY_PASSWORD`; `REQUIRE_RELEASE_SIGNING=true`
  запрещает неподписанный release;
- авто-рефреш JWT при `401` с повтором исходного запроса и защитой от
  одновременных refresh;
- поиск YouTube Music через `GET /api/v1/search?q=...` бэкенда (NewPipeExtractor
  и клиентский прокси из приложения удалены);
- воспроизведение с бэкенда: трек с каноническим id играет через
  `$baseUrl/api/v1/tracks/{id}/stream`, свежий результат поиска — через
  `$baseUrl/api/v1/stream/{videoId}` с параллельным `resolve-sync`; скачанная
  копия имеет приоритет и играет локально без сетевого запроса;
- `AuthorizedHttpClient` добавляет `Authorization: Bearer <jwt>` к запросам
  ExoPlayer (включая Range) и Coil, заранее обновляет истекающий JWT,
  использует общий с API mutex ротации refresh-токена, сохраняет токены при
  временных ошибках обновления и не использует клиентский HTTP/SOCKS5-прокси;
  обложки загружаются через `/api/v1/covers`;
- очередь SQLDelight `pending_events`: `play_complete` на пороге 80%, `skip`
  за 1–15 секунд, `repeat` после завершения; удаление только после успешного
  ответа API; миграция схемы v2 добавляет `recommendation_id`;
- `EventSyncManager` с батчами по 100, ретраями и фоновым запуском каждые 30 с;
  SQLDelight-операции и сетевой flush выполняются вне `Dispatchers.Main`;
- кэш избранного SQLDelight и fallback на него при ошибке сети;
- опциональное скачивание треков в приватное хранилище приложения: кнопка
  загрузки доступна только для треков из избранного и плейлистов (в плеере —
  для лайкнутых/плейлистных треков), прогресс, отмена, удаление и повтор при
  ошибке; 512-KiB Range-фрагменты релея склеиваются в полный файл до
  проигрывания, параллельно качается не более 4 треков, а устаревшие
  одночанковые файлы автоматически перекачиваются;
- поиск: вместо скачивания у результата кнопка «Нравится» — трек
  синхронизируется на бэкенде и сразу добавляется/убирается из избранного;
- скачивание коллекции любимых треков в стиле Spotify: переключатель в
  заголовке «Избранного» загружает все страницы `/library/likes` (до 100
  треков на запрос), показывает прогресс `Скачано X из Y`, удаляет только
  скачанные коллекцией файлы при отключении и догружает новые лайки;
- воспроизведение скачанных треков с локального `file://` URI до обращения к
  сети через `DefaultDataSource` (HTTP-релей идёт через авторизованный OkHttp);
  при отсутствии сети сохранённый профиль пользователя и кэш избранного
  позволяют открыть библиотеку и слушать загруженные треки офлайн;
- метаданные загрузок и флаг коллекции сохраняются в SQLDelight (миграция
  схемы v3) и настройках; временные `.part`-файлы удаляются при отмене или
  ошибке;
- `PlaybackService` на `MediaSessionService`: фоновое воспроизведение,
  `WAKE_LOCK` и `C.WAKE_MODE_NETWORK`, увеличенный буфер `DefaultLoadControl`
  (30–60 с, старт 2.5 с, после rebuffer 5 с), аудиофокус, обработка отключения
  наушников, уведомление с обложкой и кнопками Play/Pause, Next, Previous и
  «Нравится/Убрать из понравившихся», сохраняющее управление после сворачивания
  приложения и уничтожения Activity, полный стектрейс `PlaybackException` в лог;
- повторы при HTTP 403/410, 401/408/429/5xx и сетевых таймаутах: на бэкенде
  выполняется сброс кэша URL/свежий резолв или повтор с backoff, а плеер
  повторяет подготовку с сохранением позиции перемотки и ограниченным числом
  попыток; в UI ошибка показывается как `errorCodeName · HTTP-код · краткая
  причина` вместо общего «Source error»;
- UI обновляет позицию немедленно при возврате в foreground и опрашивает
  прогресс раз в 500 мс только при активном Activity; в фоне polling
  останавливается, а ExoPlayer/MediaSession продолжают работу;
- «Моя волна»: `GET /recommendations/wave`, очередь `QueueItem` с
  `recommendationId`, автодогрузка следующей пачки при остатке ≤ 3,
  dislike с мгновенным переходом, передача `recommendation_id` в события и
  реакции;
- очередь с автопереходом и prefetch на 75%: для свежего результата поиска
  заранее выполняется resolve-sync; внешние треки без `yt_music` источника
  получают источник на бэкенде при первом обращении к `/tracks/{id}/stream`;
- «Медиатека»: подвкладки «Избранное» и «Плейлисты» — создание личных и
  совместных плейлистов, просмотр, «Играть всё», добавление трека из поиска;
- экран плеера: панель синхронизированного текста LRCLIB, парсер LRC,
  подсветка активной строки и автоскролл, fallback на обычный текст и
  сообщение для инструментала;
- Compose UI: Auth/Settings, Волна, Поиск, Медиатека, Настройки,
  полноэкранный Player и постоянный MiniPlayer;
- debug разрешает cleartext HTTP для эмулятора `10.0.2.2` и LAN; release
  cleartext запрещает.

## Сервер по умолчанию

В debug используется `http://10.0.2.2:18080` — это хост-машина из Android
эмулятора. Для реального устройства укажите в настройках LAN-адрес компьютера
с запущенным `backend`. Для Compose-стенда bootstrap-инвайт по умолчанию —
`INV-BOOTSTRAP-TEST`.

## Проверки

На текущем окружении выполнены:

- `compileDebugKotlinAndroid` — успешно;
- `testDebugUnitTest` — 245 тестов, 0 падений;
- `assembleDebug` — успешно, APK содержит `PlaybackService`, разрешения
  `INTERNET`, `FOREGROUND_SERVICE`, `FOREGROUND_SERVICE_MEDIA_PLAYBACK`,
  `POST_NOTIFICATIONS` и debug-конфигурацию cleartext.

Ручная приёмка на эмуляторе/устройстве (поиск через бэкенд, релей аудио,
проверка уведомления при заблокированном экране) требует Android-устройства
или эмулятора и в этом окружении не выполнялась.
