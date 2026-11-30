# Проверки и публикация

Подключены оба reusable workflow из [co-visionnage/.github](https://github.com/co-visionnage/.github/tree/a75c4e38eddc70dedc83667ce75c0ba5289d3791/.github/workflows): go-ci.yml и docker-publish.yml. Зафиксирован исходный commit a75c4e38eddc70dedc83667ce75c0ba5289d3791; команды и инфраструктура адаптированы к Helmsman.

## Go CI

Проверяются все восемь backend-модулей и CLI: сборка, vet, golangci-lint, unit-тесты, интеграционные тесты с PostgreSQL и race detector, правила cleanenv/zap и актуальность сгенерированных DTO.

Чужой schema-repository, CHECKOUT_TOKEN, NATS и миграции npm удалены из тестового окружения: Helmsman применяет встроенные SQL-миграции, а очереди хранит в PostgreSQL. Интеграционный прогон требует HELMSMAN_TEST_DATABASE_URL и создаёт отдельные схемы для fixtures. Пользовательская БД для CI не требуется.

scripts/test-go.sh сохраняет отдельные логи и JUnit для каждого модуля. Ошибка теста или генератора отчёта приводит к ошибке job; логи и отчёты загружаются также после падения тестов.

govulncheck блокирует CI при уязвимостях в вызываемом коде. Gitleaks проверяет историю Git и блокирует CI при обнаружении секретов. Вместо action с GITLEAKS_LICENSE используется открытый CLI: лицензия и комментарии в PR не нужны. .gitleaks.toml разрешает только фиксированные фиктивные значения в конкретных тестовых файлах, включая старое расположение генератора в истории.

Trivy сканирует зависимости, секреты и конфигурацию, а также опубликованные образы. Его находки сохраняются в JSON-артефактах и работают в report mode, как в исходных workflows: наличие находки не блокирует CI, но ошибка самого сканера останавливает job. Отчёты требуют отдельного просмотра; зелёный CI не означает отсутствие всех уязвимостей в зависимостях или образах.

Закреплены версии Go 1.27.4, golangci-lint 2.14.0, go-junit-report 2.1.0, govulncheck 1.9.0, Gitleaks 8.30.1, Trivy 0.75.0, actionlint 1.7.12. Actions закреплены SHA с комментариями версий и обновляются Dependabot. Версии утилит в go install следует обновлять отдельно.

## Общий pipeline

ci.yml запускает Go CI и сохраняет проверки frontend (lint, типы, тесты, сборку и Playwright), сборку девяти контейнеров, Compose, Helm и Terraform. Проверки работают для PR во все ветки, включая последовательные PR разработки и Dependabot.

Job dependency-configuration проверяет Dependabot, покрытие Go-модулей и Dockerfile, ограничения публикации и SHA actions. Регрессионные тесты доказывают, что ошибки go test не теряются после генерации отчёта. Actionlint дополнительно проверяет синтаксис workflows.

Проверка workflows также сопоставляет версию Go во всех Docker builders, шагах actions/setup-go и стендах backup/restore и Keycloak. Образ Go и GOTOOLCHAIN каждого стенда должны совпадать с версией builder; расхождение останавливает CI.

## GHCR

После успешных проверок при push в main публикуются отдельные образы:
ghcr.io/<owner>/helmsman-auth, storage, topology, provisioner, executor, catalog, api-gateway, migrate и frontend (каждое имя с префиксом helmsman-).

Для каждого образа создаются теги из первых семи символов commit SHA и latest, OCI-метки source/revision, отдельный cache scope и отчёт Trivy. PR, push в develop и ручной запуск проверок не публикуют образы.

GITHUB_TOKEN получает packages:write только в job публикации; проверки имеют contents:read. В настройках организации должен быть разрешён доступ GitHub Actions к GHCR. Новый пакет может быть private по умолчанию; видимость и право связанного репозитория на публикацию проверяются в настройках пакета. Дополнительные PAT не требуются.

Deployment-манифесты автоматически не обновляются: выбранный SHA-тег нужно указать в Helm values или используемой конфигурации развертывания.

## Локальная проверка в Git Bash

```bash
pnpm --dir frontend install --frozen-lockfile
node --test scripts/*.test.mjs
node scripts/check-dependencies.mjs
node scripts/check-workflows.mjs

# Go tools устанавливаются вне зависимостей приложения.
go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
go install github.com/jstemmer/go-junit-report/v2@v2.1.0
actionlint
bash scripts/test-go.sh unit
# Для integration задайте DSN отдельной тестовой БД:
# HELMSMAN_TEST_DATABASE_URL=postgres://... bash scripts/test-go.sh integration
```

Race detection запускается в Linux с CGO. Факт запуска GitHub Actions и публикацию GHCR можно проверить только после push пользователя.

[Результат локальной проверки и находки Trivy](ci-validation.md)
