# Music Player Web Admin

Отдельная браузерная админ-панель для мониторинга прослушиваний и управления
приглашениями. Не входит в Android-клиент и работает с существующим HTTP API
бэкенда.

## Возможности

- вход только для пользователей с ролью `admin`;
- автоматическое обновление access-токена через refresh-токен (включая
  одновременные запросы);
- статистика прослушиваний за 7, 30 или 90 дней: активные слушатели, события,
  завершения и пропуски, оценка времени, повторы, новые и общие пользователи;
- график активности по дням, распределение типов событий, топ-10 треков;
- создание одноразового приглашения на 24/72/168/720 часов, копирование кода,
  журнал приглашений со статусами и пагинацией;
- адаптивный интерфейс для настольных и мобильных браузеров.

## Локальная разработка

Требуется Node.js 24+.

```powershell
cd C:\Users\Дмитрий\source\repos\music-player\web-admin
npm ci
npm run dev
```

Dev-сервер откроется на `http://localhost:5173`. Запросы `/api/*` и `/health/*`
проксируются на `http://127.0.0.1:18080` (можно переопределить переменной
`VITE_PROXY_TARGET`). Убедитесь, что API запущен:

```powershell
cd ..\backend
docker compose up --build -d api
```

## Проверки

```powershell
npm run typecheck
npm test
npm run build
```

Production-сборка находится в `dist/`.

## Запуск в Docker Compose

Сервис `web-admin` уже включён в `backend/docker-compose.yml`:

```powershell
cd C:\Users\Дмитрий\source\repos\music-player\backend
docker compose up --build -d
```

Панель будет доступна по адресу `http://localhost:18081`. Порт можно изменить:

```powershell
$env:ADMIN_WEB_PORT = "28081"
docker compose up --build -d
```

Контейнер `web-admin` состоит из двух этапов:

1. `node:24-alpine` собирает SPA;
2. `nginxinc/nginx-unprivileged` раздаёт статику и проксирует `/api/` и
   `/health/` на сервис `api:8080` внутри Compose-сети.

Благодаря same-origin прокси CORS не требуется. Nginx добавляет заголовки
безопасности (`Content-Security-Policy`, `X-Frame-Options`, `nosniff`,
`Referrer-Policy`, `Permissions-Policy`) и не кэширует `index.html`.

## Безопасность сессии

- Панель проверяет роль `admin` и при входе, и при восстановлении сессии через
  `GET /api/v1/me`; серверные admin-эндпоинты дополнительно защищены
  middleware и не доверяют клиентской проверке.
- Access- и refresh-токены хранятся в `sessionStorage` текущей вкладки и
  очищаются при закрытии вкладки или выходе. `localStorage` не используется.
- При отклонённом refresh-токене сессия очищается и панель возвращает форму
  входа с уведомлением.
- Токены не логируются и не попадают в URL.
