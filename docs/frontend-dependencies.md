# Зависимости frontend

shadcn используется как инструмент разработки и источник shadcn/tailwind.css при сборке. Он находится в devDependencies вместе с Tailwind, PostCSS и TypeScript. Сборочный этап устанавливает devDependencies; готовый standalone-сервер запускается из результата сборки. Установка только production-зависимостей предназначена для готового сервера, а не для выполнения pnpm build.

CI выполняет pnpm audit --prod --audit-level high с ненулевым кодом при HIGH/CRITICAL в production-дереве. Это дополнительная обязательная проверка; полный Trivy-отчёт по всем зависимостям сохраняется отдельно.

На 2026-10-18 полный pnpm audit сообщает HIGH GHSA-vfj7-8cjw-p6xm в braces 3.0.3 через инструменты разработки. Публичная исправленная версия 3.0.4 в registry отсутствует; GitHub Advisory Database также не указывает выпущенного исправления. Несуществующая версия не добавляется в overrides, предупреждение не исключается из полного отчёта. После выхода upstream-исправления нужно обновить lockfile и повторить lint, сборку и браузерные тесты.

Источник: [GitHub Advisory Database](https://github.com/advisories/GHSA-vfj7-8cjw-p6xm).
