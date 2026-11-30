# Helmsman

Конструктор топологий Kubernetes: Go-сервисы, PostgreSQL и интерфейс Next.js.

## Локальный запуск

Из корня репозитория выполните в Git Bash. Первый вызов запускает существующий скрипт создания секретов:

```bash
powershell.exe -NoProfile -ExecutionPolicy Bypass -File ./deployments/docker-compose/init-secrets.ps1
docker compose -f deployments/docker-compose/docker-compose.yml up --build -d
cd frontend
pnpm install --frozen-lockfile
pnpm dev
```

Gateway доступен на localhost:8000. Сервисы и PostgreSQL доступны только внутри сети Compose. Для публикации через Интернет настройте HTTPS и контролируемый reverse proxy; конфигурация Compose предназначена для локальной разработки.

Секреты создаются в `deployments/docker-compose/secrets/`, исключены из Git и контекста Docker и монтируются через Docker secrets. Скрипт сохраняет существующие файлы. JWT_SECRET должен содержать не менее 32 символов. Сервисы отказываются запускаться без него. Вне Compose используйте JWT_SECRET_FILE, DB_PASSWORD_FILE и SSH_KNOWN_HOSTS_FILE либо задайте JWT_SECRET/DB_PASSWORD через окружение. Одновременное задание значения и его файла запрещено.

Если том PostgreSQL уже создан со старым паролем, новая переменная POSTGRES_PASSWORD_FILE его не изменит. Сохраните том: запустите старый экземпляр БД и смените пароль роли helmsman интерактивно через psql / `\password helmsman`, затем положите тот же пароль в файл db_password. Не удаляйте том для смены пароля. После смены JWT-секрета все пользователи должны войти заново.

## Доступ и роли

| Действие | viewer | editor | admin |
| --- | --- | --- | --- |
| Читать свои проекты, каталог; validate/analyze | Да | Да | Да |
| Создавать, изменять, удалять свои проекты | Нет | Да | Да |
| Generate и SSH apply | Нет | Да | Да |
| Читать или изменять чужие проекты | Нет | Нет | Нет |

Новая регистрация всегда выдаёт viewer. Роль из тела регистрации не принимается. Чужой и отсутствующий проект возвращают одинаковый 404. Владение проверяется в обработчиках и SQL. Все прикладные маршруты проверяют JWT в gateway и в целевом сервисе; login/register, спецификация API и health открыты.

Роли назначает оператор БД, API назначения ролей пока отсутствует:

```bash
docker compose -f deployments/docker-compose/docker-compose.yml exec postgres psql -U helmsman -d helmsman
```

В psql выполните, заменив email:

```sql
UPDATE users SET role = 'editor', updated_at = CURRENT_TIMESTAMP
WHERE email = 'developer@example.com';
```

После смены роли войдите заново. Роль в выданном токене действует до истечения его срока (по умолчанию 1 час); немедленный отзыв токенов пока отсутствует.

Токен должен быть подписан HS256 и содержать exp, iat, ожидаемые iss/aud, UUID user_id, совпадающий sub и одну из известных ролей. Токены прежнего формата больше не принимаются. Пароль при новой регистрации: минимум 10 символов и максимум 72 байта (предел bcrypt).

## Контракт API

Все прикладные endpoint используют /api/v1; служебный /health остаётся без версии. Старые маршруты без /api/v1 возвращают 404. Общая [спецификация OpenAPI](backend/shared/api/openapi.yaml) опубликована gateway по GET /api/v1/openapi.yaml. Go DTO и TypeScript-типы генерируются из неё; frontend использует единый клиент запросов и ошибок.

Ошибки имеют формат {"error":{"code":"...","message":"...","details":[]},"request_id":"UUID"}. details необязателен; request_id совпадает с X-Request-ID. Поля JSON используют snake_case, пустые списки — [], удаление проекта — HTTP 204. Анализ графа возвращает ошибки, HA-отчёт и серверный порядок применения через /api/v1/analyze.

[Маршруты, DTO, ошибки и обновление контракта](docs/api.md).

## Проекты и миграции

Панель над графом позволяет создать проект, сохранить изменения, открыть проект из списка и удалить его с подтверждением. Сохраняются название, описание, узлы, параметры, связи, координаты и масштаб/положение камеры. После обновления страницы открывается последний сохранённый проект текущего пользователя. Старые графы без координат получают начальную раскладку.

Создание, редактирование и удаление доступны editor/admin; viewer может открывать собственные проекты. Новая регистрация получает viewer. Несохранённые изменения требуют подтверждения при переключении проекта, очистке, загрузке шаблона и выходе. При ошибке API граф остаётся в редакторе.

Auth и storage автоматически применяют версионные миграции PostgreSQL перед запуском HTTP. Старый том и его данные сохраняются; init-db.sql больше не нужен. Ошибка миграции останавливает запуск сервиса, изменения текущего запуска откатываются. Применённые SQL-файлы нельзя менять: проверяются их контрольные суммы. Подробности и добавление миграций: [docs/projects.md](docs/projects.md).

## Серверный каталог

Палитра и Inspector получают компоненты, версии, схемы настроек и правила совместимости из GET /api/v1/catalog. Поля строятся по серверной схеме: defaults, обязательность, варианты, числовые ограничения и форматы. Несовместимые варианты отключены; старые значения проектов сохраняются и показывают ошибку до явного изменения.

Те же определения используются /api/v1/validate и /api/v1/generate. Каталог содержит 10 типов компонентов, версии Kubernetes/CNI/Traefik/Longhorn и зависимости; источник — backend/shared/catalog/catalog.json. [Устройство, матрица и обновление каталога](docs/catalog.md).

## SSH apply

Executor принимает только editor/admin и использует серверный файл known_hosts. Пустой файл запрещает подключения ко всем хостам. Добавьте проверенный ключ каждой целевой машины в `deployments/docker-compose/secrets/known_hosts` в формате OpenSSH: `host ssh-ed25519 BASE64_KEY`; для порта, отличного от 22: `[host]:port ssh-ed25519 BASE64_KEY`. Сверяйте fingerprint по доверенному каналу; результат ssh-keyscan сам по себе не подтверждает подлинность сервера. При изменении файла пересоздайте executor, чтобы загрузить новые ключи.

Ключ клиента используется только на время запроса и не сохраняется. Максимум 4 SSH-команды одновременно, 90 секунд на запрос, 10 секунд на соединение/handshake; stdout и stderr ограничены 1 MiB каждый. Отмена запроса закрывает SSH-соединение. Тела запросов, ключи и сырой вывод команд не пишутся в журнал сервиса.

## Ограничения HTTP

Все сервисы: тело до 1 MiB, 120 запросов/минуту с начальным запасом 30 на TCP IP. Login/register дополнительно ограничены 10 запросами/минуту с запасом 5. Переполнение возвращает 413 или 429 с Retry-After. Недоверенные X-Forwarded-For не влияют на лимит. При использовании reverse proxy клиенты с одним TCP IP делят лимит; настройку доверенных прокси необходимо проектировать отдельно.

Настройки: HTTP_MAX_BODY_BYTES (до 16 MiB), HTTP_RATE_PER_MINUTE, HTTP_RATE_BURST, JWT_EXPIRY (1m–24h), JWT_ISSUER и JWT_AUDIENCE. У HTTP-сервера ограничены размер заголовков, время чтения, записи и простоя.

## Проверки

Проверки запускаются из корня репозитория в Git Bash. Для воспроизводимого запуска используются Node.js 24, pnpm 11.20.0 и Go 1.27.4:

```bash
pnpm --dir frontend install --frozen-lockfile
pnpm --dir frontend api:check
pnpm lint
pnpm typecheck
pnpm test
pnpm build
pnpm --dir frontend exec playwright install chromium
pnpm --dir frontend test:e2e
```

Lint проверяет весь frontend; ошибки и предупреждения останавливают команду. TypeScript проверяется отдельно и при production-сборке Next.js. Проверка типов не изменяет tracked-кэш компилятора. Браузерные тесты проверяют CRUD проектов, восстановление графа, viewer, подтверждения и ошибки сохранения; перед ними нужна production-сборка. На Windows можно использовать установленный Edge: PLAYWRIGHT_CHANNEL=msedge pnpm --dir frontend test:e2e. Контрактные тесты проверяют маршруты и DTO, единые ошибки и передачу JWT. Тесты также проверяют клиентскую сессию, отказ lint при ошибках/предупреждениях, отказ сборки при ошибке типов и остановку backend-проверок при сбое любого модуля. Они создают временные проекты без изменения исходников приложения; для тестов CI нужен Bash.

Backend-проверки во всех модулях:

```bash
bash scripts/check-backend.sh build
bash scripts/check-backend.sh test
bash scripts/check-backend.sh vet
```

Режим test запускает go test -v -race ./...; race detector требует CGO и C-компилятор. В CI эти команды выполняются на Ubuntu с Go 1.27.4. Генерация Go DTO проверяется командой go generate ./api в backend/shared; обновление TypeScript-типов — pnpm --dir frontend api:generate. Отдельная frontend-задача устанавливает зависимости по frozen lockfile и проверяет генерацию TypeScript-типов и запускает lint, typecheck, тесты и сборку. Ошибки проверок завершают задачу с ненулевым кодом.

Интеграционные тесты миграций используют HELMSMAN_TEST_DATABASE_URL с URL отдельной тестовой PostgreSQL 16; в CI она запускается автоматически. Каждый тест создаёт и удаляет собственную схему.

Для Compose: docker compose -f deployments/docker-compose/docker-compose.yml config --quiet. DB_PASSWORD должен содержать минимум 16 байт. Только тесты сессии: pnpm --dir frontend test:auth.

План дальнейшей разработки: [docs/development-plan.md](docs/development-plan.md).

## Анализ топологии

Допустимые связи, циклы, IP/CIDR, HA-кворум, домены отказа и зависимости проверяются общей серверной реализацией. Кнопка Analysis показывает стадии; Generate artifacts получает серверные YAML/scripts. HA Template создаёт три control-plane со stacked etcd и резервированную схему. Подробнее — [topology.md](docs/topology.md).

## Генерация установочного пакета

Generate artifacts формирует серверный пакет подготовки хостов, индивидуальных kubeadm init/join, runtime, LB/external etcd и кластерных компонентов Helm. UI проверяет SHA-256/manifest/зависимости и скачивает TAR с исходными правами. Токены, ключи и пароли создаются при исполнении на Linux; в API их нет.

Цель первого испытания — Ubuntu/Debian VM в будущем локальном Proxmox. Создание VM и SSH jobs пока выполняются отдельно. [Файлы, настройки, порядок установки и ограничения](docs/generation.md).

## Развёртывание и эксплуатация

- [Контейнеры, секреты, readiness и обновления](docs/operations.md)
- [Kubernetes и Helm](docs/kubernetes.md)

- [Локальные VM в Proxmox через Terraform](docs/proxmox.md)

## Разработка и CI

- [Правила Go: cleanenv и zap](docs/go-conventions.md)
- [Dependabot и группировка обновлений](docs/dependency-updates.md)
- [Общие workflows и публикация в GHCR](docs/ci-workflows.md)
