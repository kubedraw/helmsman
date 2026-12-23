# Резервное копирование и восстановление PostgreSQL

Скрипты используют PostgreSQL client tools того же major, что сервер, или новее. Текущий Compose использует PostgreSQL 19. Пароль передавайте через PGPASSFILE/libpq, а не аргументы команды. Dump содержит данные пользователей, команд, проектов и историю: храните его вне Git в частном каталоге и шифруйте при переносе во внешнее хранилище.

## Backup

```bash
export PGHOST=127.0.0.1
export PGPORT=5432
export PGUSER=helmsman
export PGDATABASE=helmsman
export PGPASSFILE=/private/helmsman.pgpass
mkdir -m 700 -p "$HOME/helmsman-backups"
bash scripts/backup-database.sh "$HOME/helmsman-backups/helmsman-$(date -u +%Y%m%dT%H%M%SZ).dump"
```

pg_dump создаёт согласованный custom-format снимок, включая bytea-артефакты, функции, ограничения и миграционную историю. Архив проверяется pg_restore --list и атомарно публикуется через hard link в том же каталоге. Существующий файл, symlink или каталог назначения не перезаписывается; частичный файл удаляется при ошибке. Каталог должен поддерживать hard links. Роли PostgreSQL и внешние runtime secrets не входят в backup; их резервируют отдельно.

Снимок не равен point-in-time recovery: изменения после начала dump в него не входят. Для требуемых RPO/RTO нужны отдельные retention, off-site хранение и WAL/PITR.

## Restore

Остановите доступ к восстанавливаемому окружению и все workers. Подготовьте новую пустую БД, принадлежащую прикладному пользователю. Скрипт не создаёт и не очищает базы.

```bash
createdb --owner=helmsman helmsman_recovered
export PGDATABASE=helmsman_recovered
bash scripts/restore-database.sh "$HOME/helmsman-backups/backup.dump"
```

Restore отказывается работать с postgres/template0/template1 и непустой целевой БД. В private temporary directory декодируется SQL; затем весь restore и аннулирование credentials выполняются одной транзакцией psql с ON_ERROR_STOP. Любая ошибка откатывает всю операцию. Очистка непустой БД, --clean и --create не используются.

Обязательная часть restore:

- удалить browser_sessions и незавершённые oidc_states;
- увеличить session_version всех пользователей;
- отозвать все API-токены, активные в снимке.

Это предотвращает возвращение старых доступов после восстановления копии. Пользователи входят заново, CLI-токены выпускаются заново. Исторические OIDC identities сохраняются. Архив с неполной схемой Helmsman не проходит аннулирование credentials; операция целиком откатывается.

После восстановления сначала проверьте migrations/readiness, пользователей, роли и членство команд: они отражают состояние на момент backup. Проверьте задания и целевые хосты перед включением workers. Старое running execution с истёкшим lease получает interrupted/runner_lost и не исполняется повторно; неопределённая host reservation сохраняется. Очередь queued также требует осмотра оператором. Восстановление БД не откатывает изменения на Kubernetes-хостах.

## Воспроизводимая проверка

```bash
node scripts/database-recovery.mjs
```

Нужны Node.js 24, Git, tar и Docker. Создаётся PostgreSQL 19 в собственной сети без портов хоста, отдельные source/target/invalid БД и случайный пароль. Production БД и работающие сервисы не используются. HELMSMAN_RECOVERY_GO_IMAGE позволяет выбрать локальный образ с Go 1.27.5 и C compiler; по умолчанию используется golang:1.27.5.

Перед тестами проверяется фактический server_version_num, который сохраняется в result.json вместе с major. CI сверяет major в Compose, интеграционных тестах и общем образе PostgreSQL для стендов восстановления и Keycloak. Проверяется backup/restore внутри PostgreSQL 19. Перенос данных с PostgreSQL 18 на 19 требует отдельной проверки.

Проверяются настоящие pg_dump/pg_restore: отказ перезаписи backup, повреждённый архив с читаемым TOC, откат SQL при неполной схеме, отказ непустой цели, migration checksums/idempotency, две редакции и работа history trigger, bytea и SHA-256 пакетов/артефактов, роли команд, шаблоны, очищенные credentials и fencing прежнего running execution.

Готовность проверяется по TCP: временный socket-only сервер initdb не считается запущенной БД. Отчёты находятся в tmp/database-recovery-reports/<ID>; при сбое команды failure.log содержит ограниченную диагностику с удалённым паролем и credentials URL. В CI отчёты сохраняются как database-recovery-results и при ошибке проверки. Все контейнеры/сеть и временные credentials удаляются по ownership label и точному private пути. Go caches сохраняются. Проверка обязательна в CI deployments; её нельзя отключить условием или подавлением ошибки.
