# Обновления зависимостей

Dependabot проверяет GitHub Actions, все девять Go-модулей, frontend (pnpm), Dockerfile, Docker Compose и Terraform раз в неделю. В каждой экосистеме все patch и minor версии объединяются в один PR; major версии приходят отдельными PR. Несколько директорий Go или Docker относятся к одной группе соответствующей экосистемы.

CI проверяет покрытие реальных манифестов и правила группировки:
`pnpm --dir frontend install --frozen-lockfile`, затем `node --test scripts/check-dependencies.test.mjs` и `node scripts/check-dependencies.mjs`.

Конфигурация начинает работать после попадания .github/dependabot.yml в default branch репозитория. Dependabot PR проходят те же проверки, что и обычные PR. Автоматическое слияние не включено. Группировка относится к плановым version updates; security updates регулируются настройками GitHub репозитория.

Добавляя сервис или Dockerfile, включите его директорию в конфигурацию — проверка CI обнаруживает пропущенные манифесты.

Основа: https://github.com/co-visionnage/.github/blob/a75c4e38eddc70dedc83667ce75c0ba5289d3791/.github/dependabot.yml
Параметры: https://docs.github.com/en/code-security/reference/supply-chain-security/dependabot-options-reference
