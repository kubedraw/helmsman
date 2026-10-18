# Контракт API v1

Единственный источник контракта — [OpenAPI](../backend/shared/api/openapi.yaml). Gateway публикует его по GET /api/v1/openapi.yaml. Из него генерируются Go DTO в backend/shared/api/types.gen.go и TypeScript-типы в frontend/lib/api.generated.ts.

Все прикладные маршруты имеют префикс /api/v1 и используют одинаковые пути в gateway и внутренних сервисах. Старые пути /auth, /projects, /validate и другие больше не обслуживаются. Служебный GET /health остаётся без версии для проверок контейнеров.

## Маршруты

| Метод | Путь после /api/v1 | Доступ | Результат |
| --- | --- | --- | --- |
| POST | /auth/register | Без JWT | 201, id/email/role; новая роль viewer |
| POST | /auth/login | Без JWT | 200, token |
| GET | /projects | Любая роль | 200, массив собственных проектов |
| POST | /projects | editor/admin | 201, собственный проект |
| GET | /projects/{id} | Любая роль | 200, собственный проект |
| PUT | /projects/{id} | editor/admin | 200, обновлённый собственный проект |
| DELETE | /projects/{id}?expected_revision=N | editor/admin | 204; 400 без ревизии, 409 при конфликте |
| GET | /projects/{id}/revisions | Доступ к проекту | 200, items и необязательный next_before |
| GET | /projects/{id}/revisions/{revision} | Доступ к проекту | 200, сохранённые метаданные и topology |
| POST | /projects/{id}/revisions/{revision}/restore | Запись в проект | 200, текущий Project с монотонной revision |
| POST | /validate | Любая роль | 200, valid и errors |
| POST | /analyze | Любая роль | valid/errors/warnings, HA, зависимости и стадии; при ошибках без плана |
| GET/POST | /projects/{id}/bundles | Доступ/запись в проект | Список/сохранение архива по revision |
| GET/DELETE | /project-bundles/{id} | Доступ/запись в проект | Метаданные/удаление архива |
| GET | /project-bundles/{id}/download | Доступ к проекту | Сохранённый TAR по ID |
| POST | /generate | editor/admin | 200, canonical artifacts/steps, ревизия, SHA-256 и совместимые поля |
| POST | /apply | editor/admin | 200, status/stdout/stderr |
| GET | /catalog | Любая роль | 200, revision/components/compatibility_rules и прежние списки версий |
| GET | /openapi.yaml | Без JWT | 200, спецификация YAML |

JWT передаётся в Authorization: Bearer TOKEN. Владение проектом проверяется независимо от роли; чужой и отсутствующий проект возвращают 404. Ограничения запросов и SSH сохраняются. Apply исполняет одну SSH-команду; выполнение всего графа пока не подключено.

## DTO и пустые значения

Имена JSON-полей используют snake_case. Node содержит id, type, name, необязательные ip, labels, properties, label и position; значения в labels/properties — строки, включая числовые настройки. Edge содержит id, source и target, необязательные source_handle/target_handle. Topology требует массивы nodes и edges и допускает viewport. Все поддержанные type берутся из общего NodeType в спецификации.

Метаданные редактора добавлены в версию спецификации 1.1.0 с сохранением маршрутов /api/v1. label — отображаемое имя, name — имя хоста. position содержит x/y; viewport — x/y/zoom. Координаты ограничены ±1 000 000, zoom — от 0.01 до 10. Эти поля необязательны: сохранённые старые графы остаются совместимыми. UI восстанавливает отсутствующие координаты и значения настроек из каталога.

Оболочка запросов validate/analyze/generate содержит topology. Generate дополнительно принимает kubernetes_version. Проверка формы запроса по OpenAPI предшествует бизнес-логике: отсутствующие обязательные поля, неизвестные поля, неверные типы и недопустимые значения возвращают 400. Проверка семантики топологии возвращает HTTP 200 с valid:false и непустым errors.

Пустые списки возвращаются как [], включая errors при успешной валидации. Сохранённая топология проекта может быть null, если граф не задан. PUT обновляет только переданные поля: отсутствующее поле сохраняет прежнее значение, description:"" очищает описание, topology:null очищает граф. name:null и name:"" не принимаются.

Начиная с OpenAPI 1.7.0, Project всегда содержит revision, а PUT /projects/{id} требует expected_revision. Отсутствующая или некорректная ревизия возвращает 400. При устаревшей ревизии сервер возвращает 409 conflict и не меняет проект; повтор с новой ревизией допускается только после явного разрешения конфликта пользователем. Счётчик учитывает граф и метаданные; [восстановление конфликта в UI](projects.md).

~~~json
{"expected_revision": 7, "description": "Updated description"}
~~~

OpenAPI 1.8.0 добавляет историю проектов. GET revisions принимает before (положительный номер, строго меньше него) и limit (1–100, по умолчанию 20). Курсор next_before передаётся без изменения; summaries не содержат граф/описание. Restore требует JSON {"expected_revision": 7}; прежние снимки не меняются, права доступа не откатываются. Отсутствующая редакция или чужой проект дают 404, недостаточные права — 403, конфликт — 409. API-токенам нужны projects:read для чтения и projects:write для восстановления. Ответы истории имеют Cache-Control: no-store. [Поведение UI и обновление БД](projects.md).

Register требует минимум 10 Unicode-символов и максимум 72 UTF-8 байта пароля. Login сохраняет возможность входа старых пользователей с более короткими паролями. Email нормализуется удалением пробелов по краям и проверяется auth-сервисом.

## Каталог компонентов

GET /catalog содержит revision, components и compatibility_rules. Компонент задаёт kind, label/short/description/category, settings_schema, property_order, requires, версии и необязательные version_field/variant_field. SettingsSchema — описанное подмножество JSON Schema; существующие settings передаются строками в Node.properties. Прежние kubernetes_versions, cnis и helm_charts сохраняются.

Схемы, версии и совместимость добавлены в OpenAPI 1.3.0. /validate дополняет проверку графа ограничениями каталога. /generate отклоняет несовместимые настройки с 400 validation_failed и details; явный kubernetes_version проверяется как эффективная версия всех control-plane. Отсутствующее известное поле использует default каталога, явная пустая строка проверяется как введённое значение.

[Схемы, совместимость, Inspector и обновление каталога](catalog.md).

## Ошибки

Любая прикладная ошибка, включая ошибки JWT, RBAC, лимитов, маршрутов и upstream, использует ErrorResponse:

~~~json
{
  "error": {
    "code": "validation_failed",
    "message": "request does not match the API schema",
    "details": [
      { "field": "topology.nodes", "message": "invalid or missing value" }
    ]
  },
  "request_id": "2b0abc58-1df2-4f5e-9f11-9a529ef2c023"
}
~~~

details необязателен. request_id совпадает с X-Request-ID; переданный корректный UUID сохраняется, остальные значения заменяются новым UUID. Заголовок доступен frontend через CORS. Код ошибки стабилен; message предназначен для отображения человеку.

| HTTP | error.code |
| --- | --- |
| 400 | bad_request или validation_failed |
| 401 | unauthorized |
| 403 | forbidden |
| 404 | not_found |
| 405 | method_not_allowed, также Allow |
| 409 | conflict |
| 413 | payload_too_large |
| 429 | rate_limited, также Retry-After |
| 500 | internal_error |
| 501 | not_implemented |
| 502 | upstream_unavailable |
| 504 | timeout |

Ошибки не содержат внутренние исключения, приватные ключи и вывод неуспешной SSH-команды. Успешная команда возвращает stdout и stderr в ApplyResponse.

Единый frontend-клиент выбрасывает ApiError с status/code/requestId/details. Ответ 401 от защищённого endpoint очищает сессию; 403 сохраняет её. Ответ 204 не разбирается как JSON. Для не-JSON ошибки proxy используется безопасное сообщение с HTTP-статусом.

## Изменение контракта

Редактируйте OpenAPI, затем обновите оба набора типов из корня в Git Bash:

~~~bash
(cd backend/shared && go generate ./api)
pnpm --dir frontend api:generate
pnpm --dir frontend api:check
~~~

Генераторы закреплены: oapi-codegen 2.4.1 и openapi-typescript 7.13.0. Требуются Go 1.22.5 или новее, Node.js 24 и pnpm 11.20.0. CI проверяет воспроизводимость Go- и TypeScript-генерации; контрактные тесты проверяют реальные DTO, ответы и маршруты.

## Локальная миграция

Gateway: http://localhost:8000/api/v1. Frontend по умолчанию использует /api/v1, а Next.js передаёт весь префикс в gateway. HELMSMAN_API_URL задаёт адрес gateway без /api/v1. Браузер всегда использует свой /api/v1; внешний origin задаётся BROWSER_ORIGIN в backend.

Для обновления работающего стека:

~~~bash
docker compose -f deployments/docker-compose/docker-compose.yml up --build -d
pnpm --dir frontend dev
~~~

Перезапустите frontend после изменения HELMSMAN_API_URL. Миграция API не требует удаления тома PostgreSQL.

## Анализ и HA

/analyze использует те же семантические правила, что /validate и /generate. AnalyzeResponse содержит errors/warnings, bootstrap_node_id, api_endpoint, ha, dependencies, node_order и stages. Ошибочный граф получает HTTP 200, valid:false и пустые dependencies/node_order/stages; /generate для него возвращает 400 validation_failed. Порядок детерминирован, CNI зависит от bootstrap API, а графовые связи не подменяют порядок установки. Подробнее — [topology.md](topology.md).

Поддерживаются максимум 1000 узлов и 5000 связей. Явный kubernetes_version проверяется как эффективная версия всех control-plane; frontend передаёт его только при явном переопределении. Для external etcd YAML включает endpoints и пути клиентских сертификатов.

## Установочный пакет

OpenAPI 1.4.0 расширяет GenerateResponse: bundle_version, topology_hash, catalog_revision, artifacts, steps и warnings. Каждая Artifact содержит path/content/mode/kind/node_id/sha256; steps описывают подготовку, PKI и зависимости исполнения по целевым IP. kubeadm_config/provision_script/join_script равны каноническим файлам пакета. Ошибки параметров генерации возвращают 400 validation_failed с details; приватные данные генерируются только при исполнении на Linux.

[Устройство пакета, экспорт TAR и параметры узлов](generation.md).

Браузерные сессии: POST/GET/DELETE /api/v1/auth/session, HttpOnly cookie и X-Helmsman-CSRF. Явный bearer-вход и API-токены CLI сохраняются отдельно. Контракт OpenAPI 1.6.0 и [управление сессиями](sessions.md) описывают параметры.


## Сохранённые пакеты по ревизии

OpenAPI 1.9.0 описывает ProjectBundle и CreateProjectBundleRequest. POST /projects/{id}/bundles принимает только {"revision": 7}, использует сохранённый граф и возвращает 201 после фиксации точных байтов архива. Manifest содержит project.id/revision; скачивание по /project-bundles/{id}/download не перегенерирует пакет. В UI доступны создание, проверенное скачивание и удаление с подтверждением.

[Привязка, права, квоты, заголовки скачивания и миграция](project-bundles.md).
