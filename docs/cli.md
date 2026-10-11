# API-токены и CLI

В интерфейсе откройте API tokens. Выберите необходимые scopes и срок (1 минута — 90 дней; UI предлагает дни). Токен показывается один раз; храните его в секретном файле или менеджере секретов. База хранит SHA-256 от случайного секрета, scopes, срок и метаданные. Отзыв немедленно запрещает новые запросы и отменяет ожидающие задания, а для выполняющихся запрашивает отмену. SSE проверяет отзыв в PostgreSQL при каждом чтении событий. История остается доступна владельцу через действующую сессию.

Scopes разрешают операции, но не меняют роль и членство. projects:write и jobs:write нужны для записи/симуляции; execution:run дополнительно требуется для реального выполнения. jobs:read включает результат, события и логи; artifacts:read — скачивание по ID. Токен не может создавать другие токены, менять сессию или входить через OIDC.

Сборка (Git Bash):
```bash
cd cli
go build -o helmsman.exe .
export HELMSMAN_API_URL=https://helmsman.example/api/v1
export HELMSMAN_API_TOKEN_FILE=/private/path/helmsman-token
./helmsman.exe projects
./helmsman.exe jobs
./helmsman.exe simulate PROJECT_UUID GRAPH_REVISION
./helmsman.exe watch JOB_UUID
./helmsman.exe status JOB_UUID
./helmsman.exe cancel JOB_UUID
./helmsman.exe download ARTIFACT_UUID artifact.sh
./helmsman.exe logs JOB_UUID run.jsonl
```
Для локального development допустим http://127.0.0.1:8000/api/v1. Удаленный HTTP и перенаправления запрещены. Не передавайте токен аргументом командной строки. Альтернатива файлу — HELMSMAN_API_TOKEN; задавайте только один источник. Защитите файл правами 0600 на Linux и ACL на Windows. CLI проверяет SHA-256 артефакта, не перезаписывает существующий файл, удаляет неполный новый файл и ограничивает скачивание 32 MiB. watch выводит JSONL с последовательными событиями и завершает процесс ошибкой при failed/cancelled/interrupted.

В сервисах AUTH_INTERNAL_URL указывает на auth (по умолчанию http://helmsman-auth:8081). Resolver не опубликован gateway: он требует короткую подписанную служебную JWT, привязанную к хешу credential. Ответ также подписан, живет максимум минуту и не принимается как обычная пользовательская сессия. В production используйте TLS/сетевую изоляцию между сервисами. JWT_SECRET доступен только доверенным сервисам. Недоступность resolver закрывает доступ с 503.
