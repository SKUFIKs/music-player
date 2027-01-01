# Music Player

Кроссплатформенный музыкальный плеер: Go-бэкенд, Android-клиент на Kotlin
Multiplatform / Compose Multiplatform и отдельная веб-панель администратора.

```text
.
├── backend/    # Go, PostgreSQL 17, Prometheus, Docker Compose
├── client/     # KMP + Compose Multiplatform (Android), OpenAPI-клиент, плеер
└── web-admin/  # React + TypeScript + Vite, отдельная веб-админка
```

Для администраторов доступны вкладка «Админка» в Android-клиенте и отдельная
веб-панель: сводка и дневная динамика прослушиваний, распределение событий,
топ треков, создание одноразовых приглашений и история их использования.
Серверные эндпоинты — `GET /api/v1/admin/overview` и
`GET /api/v1/admin/invites` (см. [backend/README.md](backend/README.md#админка)).

Документация:

- [backend/README.md](backend/README.md) — запуск API, тесты и метрики;
- [backend/docs/stage_1_backend_specification.md](backend/docs/stage_1_backend_specification.md) — Этап 1;
- [backend/docs/SPEC_STAGE_2.md](backend/docs/SPEC_STAGE_2.md) — Этап 2;
- [backend/docs/stage_3_recommendations_telemetry_playlists_specification.md](backend/docs/stage_3_recommendations_telemetry_playlists_specification.md) — Этап 3;
- [backend/docs/stage_3_execution_plan.md](backend/docs/stage_3_execution_plan.md) — план и контракты Этапа 3;
- [backend/api/openapi.yaml](backend/api/openapi.yaml) — контракт API;
- [client/README.md](client/README.md) — сборка Android-клиента и структура модулей;
- [web-admin/README.md](web-admin/README.md) — запуск, тесты и Docker-сборка веб-панели;
- [docs/RELEASE.md](docs/RELEASE.md) — CI/CD, Android APK-релизы, подпись, GitHub Environments и правила безопасности.

## CI/CD и релизы

- `ci.yml` — тесты backend с PostgreSQL и `govulncheck`, тесты и аудит
  web-admin, Android unit-тесты и debug APK, Gitleaks;
- `release.yml` — сборка подписанного APK по тегам `vX.Y.Z` и pre-release APK
  по тегам `vX.Y.Z-debug.N` / `beta` / `dev`, публикация GitHub Release;
- `docker-publish.yml` — публикация образов backend и web-admin в GHCR.

Подпись release-сборки читается из GitHub Environment `release`. Ключ и
пароли не хранятся в репозитории; инструкции и схема версий описаны в
[docs/RELEASE.md](docs/RELEASE.md).

Быстрый запуск бэкенда:

```powershell
cd backend
docker compose up --build -d
```

API будет доступен на `http://localhost:18080`, веб-админка — на
`http://localhost:18081`, тестовый bootstrap-инвайт — `INV-BOOTSTRAP-TEST`.
Сборка Android-клиента:

```powershell
cd client
.\gradlew.bat :composeApp:assembleDebug
```
