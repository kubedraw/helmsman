# Версия Node.js для frontend

Builder использует node:24-bookworm-slim, runtime — gcr.io/distroless/nodejs24-debian13:nonroot. В CI также применяется Node.js 24. Поле engines.node ограничено 24.x, а @types/node — веткой 24.

Node.js 24 сохраняется как поддерживаемая ветка, которая уже используется production runtime. Поддерживаемые релизы: https://nodejs.org/en/about/previous-releases. Образы distroless: https://github.com/GoogleContainerTools/distroless#what-images-are-available.

check-containers проверяет builder, runtime, engines и типы до сборки образа. check-workflows дополнительно проверяет все шаги actions/setup-node. Регрессионные тесты включены в обязательный job dependency-configuration.

Следующий переход на major требует согласованного изменения builder, runtime, engines.node, @types/node и CI. Закрепление patch и digest образов поддерживается.
