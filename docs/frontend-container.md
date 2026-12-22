# Версия Node.js для frontend

Builder использует node:24-bookworm-slim, runtime — gcr.io/distroless/nodejs24-debian13:nonroot. В CI также применяется Node.js 24. Поле engines.node ограничено 24.x, а @types/node — веткой 24.

Node.js 24 сохраняется как поддерживаемая ветка, которая уже используется production runtime. Поддерживаемые релизы: https://nodejs.org/en/about/previous-releases. Образы distroless: https://github.com/GoogleContainerTools/distroless#what-images-are-available.

check-containers проверяет builder, runtime, engines и типы до сборки образа. check-workflows дополнительно проверяет все шаги actions/setup-node. Регрессионные тесты включены в обязательный job dependency-configuration.

Node.js 25 завершил поддержку 1 июня 2026 года: [официальный график](https://github.com/nodejs/Release/blob/main/schedule.json). Dependabot исключает только эту ветку для Docker-образа node через `versions: ["~> 25.0"]`; Docker использует синтаксис Bundler, и диапазон означает >= 25.0, < 26.0. Обновления 24.x и будущие major продолжают проверяться. В CI разрешено только это точное исключение: wildcard, другие пакеты, другие экосистемы и более широкие диапазоны отклоняются.

Следующий переход на major требует согласованного изменения builder, runtime, engines.node, @types/node и CI. Закрепление patch и digest образов поддерживается.
