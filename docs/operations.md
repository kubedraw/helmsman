# Эксплуатация Helmsman

## Локальный запуск

Git Bash, Docker Desktop с Linux containers, Node 24 и Go 1.27.2:

```bash
bash deployments/docker-compose/init-secrets.sh
docker compose -p helmsman -f deployments/docker-compose/docker-compose.yml up --build -d
```

UI: http://localhost:3001, API: http://localhost:8000. Для параллельного стенда задайте другой project name, API_PORT и FRONTEND_PORT. PostgreSQL не публикуется на хост; данные находятся в отдельном volume проекта Compose. Команда down без --volumes сохраняет данные. JWT и пароль БД генерируются в исключённой из Git папке secrets; повторный запуск сохраняет существующие значения.

Исполнение выключено по умолчанию. Для включения подготовьте inventory.json и SSH-файлы по [инструкции](execution-ssh.md), перепишите пути внутри inventory на /run/helmsman/inventory. Укажите абсолютный EXECUTION_INVENTORY_DIR и добавьте второй файл Compose:

```bash
docker compose -p helmsman -f deployments/docker-compose/docker-compose.yml -f deployments/docker-compose/docker-compose.execution.yml up --build -d
```

Файлы должен читать UID 65532. В production запрещено allowDevelopment: требуются явные userIds/teamIds. SSH host keys сверяются с доверенным known_hosts и fingerprint. Исходящий SSH разрешайте только к выделенным хостам.

## Production

Все backend образы работают без shell и root, frontend использует standalone Next.js и distroless Node. Runtime API URL задаётся через HELMSMAN_API_URL; SSE, cookie OIDC и скачивание артефактов проходят через серверный proxy. Следуйте [официальному описанию distroless](https://github.com/GoogleContainerTools/distroless).

Соберите образы командой IMAGE_TAG=<версия> bash scripts/build-images.sh, проверьте и опубликуйте их в собственном registry. Фиксируйте tag или digest; пример ghcr.io/kubedraw/helmsman не означает наличие опубликованного релиза.

Обязательны ENV=production, HTTPS ingress и внешняя PostgreSQL с DB_SSL_MODE=verify-full, доверенным CA и подходящим hostname. Секреты передаются через *_FILE или Kubernetes Secret. Не включайте пароли, JWT, SSH private keys и API-токены в репозиторий, image или Terraform state. DB_PASSWORD имеет минимум 16 байт, JWT_SECRET минимум 32. Один JWT secret используется всеми сервисами; его ротация отзывает сессии. API-токены имеют независимые срок и отзыв.

OIDC использует точный внешний адрес callback, совпадающий с origin frontend; настройка описана в [OIDC](oidc.md). Ограничьте публичный доступ API gateway ingress/network policy, метрики оставьте внутри инфраструктуры. Лимиты тела (1 MiB), запросов и ресурсов задаются явно. Включайте TLS и подходящие proxy timeouts для SSE.

## Состояние, обновление и наблюдение

GET /health проверяет процесс. GET /ready проверяет доступность БД, все миграции, worker; gateway также проверяет readiness всех upstream. GET /metrics выдаёт Prometheus HTTP counter/histogram, in-flight, память, goroutines, DB pool, задания и reservations. Метки маршрутов не содержат ID пользователей/проектов. В production логи JSON; секретный вывод SSH редактируется до сохранения.

Миграции идемпотентны под PostgreSQL advisory lock; применяются при запуске и отдельным образом migrate перед обновлением. Делайте backup БД перед обновлением, проверяйте восстановление на отдельной БД. [Скрипты backup/restore и проверка восстановления](database-recovery.md) используют пустую целевую БД и аннулируют прежние browser/OIDC/API credentials. Нельзя откатывать бинарники ниже применённой несовместимой схемы. История, события, графы и артефакты сохраняются в PostgreSQL; резервируйте её и контролируйте рост. Ограничения на артефакты/логи — в [истории](history.md); автоматическое удаление истории не включено.

SIGTERM снимает readiness, останавливает приём HTTP и отменяет worker. SSH-процесс останавливается и проверяется перед освобождением host reservation; grace period 120 секунд. Потеря связи/неподтверждённая остановка даёт interrupted и сохраняет reservation. Оператор сначала проверяет хост и завершает оставшиеся процессы, затем восстанавливает доступ; автоматического повторного исполнения нет. Частичная установка не откатывается автоматически: выделите чистые VM для нового запуска. Смотрите [execution runner](execution-runner.md).

## Обновление проверки сессий

С миграцией 000010 JWT привязан к текущей версии аккаунта. После обновления нужен повторный вход; обновляйте auth, gateway и остальные сервисы согласованно. Проверка защищённых запросов теперь требует доступности auth и БД. Подробности, ручной отзыв и поведение при отказах — в [управлении сессиями](sessions.md).

## Браузерные сессии

В production задайте BROWSER_ORIGIN=https://<внешний UI host>; он должен совпадать с origin браузера и OIDC_FRONTEND_URL. Helm использует ingress.host, альтернативный адрес — http.browserOrigin. Для отдельного pnpm dev: BROWSER_ORIGIN=http://localhost:3000 перед запуском Compose backend. Cookies, CSRF, миграция 000011 и подтверждённый серверный logout описаны в [сессиях](sessions.md).
