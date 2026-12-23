# Проверка настоящего Keycloak

Локальный opt-in стенд поднимает отдельные Keycloak 26.8.0 и PostgreSQL 19 в случайной Docker-сети. Порты на хост не публикуются; callback и issuer доступны по loopback внутри общей сетевой namespace Keycloak и Go runner. Пользовательский Keycloak, база и работающий сайт не изменяются.

```bash
node scripts/keycloak-integration.mjs
```

Нужны Docker, Node.js 24, Git и tar. Образ Go по умолчанию golang:1.27.5. HELMSMAN_KEYCLOAK_GO_IMAGE позволяет выбрать локальный совместимый образ с Go и C compiler для race detector. Загрузка образов требует доступа к реестрам.

Стенд импортирует одноразовый realm с confidential client: Authorization Code включён, PKCE S256 обязателен, password grant и service accounts выключены. Client secret, пароль тестового пользователя и пароль PostgreSQL генерируются заново, передаются через частные временные файлы и не выводятся в консоль.

Проверка выполняет настоящий HTTP form login на Keycloak, обмен кода с code_verifier, discovery/JWKS и проверку подписанного ID token. Первый экземпляр auth сохраняет state в PostgreSQL, второй принимает callback. Дополнительно проверяются:

- отклонение callback с неверным browser correlation cookie без расходования правильного state;
- одноразовое использование сохранённого state и запрет повторного callback;
- выдача HttpOnly SameSite=Lax cookie и публичного DTO без JWT;
- новый OIDC-пользователь получает роль viewer;
- восстановление сессии и серверный отзыв cookie после выхода, включая скопированный cookie.

Это проверка реального OIDC-протокола через HTTP, без подмены provider/token endpoint. Автоматизация HTML-формы не подтверждает весь интерфейс браузера, MFA, внешние providers, production TLS или настройки пользовательского realm.

Go-тест TestKeycloakAuthorizationCodeAcrossAuthReplicas пропускается без тестового окружения. Он принимает только фиксированный loopback issuer одноразового realm. Обычные unit/CI-тесты не требуют доступного Keycloak.

Локальный отчёт tmp/keycloak-reports/<ID>/result.json содержит исход, exit code и проверенный server_version_num PostgreSQL. Test.log содержит стадии проверки. Callback URL с кодом, cookies, токены и пароли не записываются. При любом исходе runner удаляет только ресурсы со своим ownership label, включая временные credentials и отдельную базу. Go caches остаются.

## Проверенный результат

2026-10-18: реальный Keycloak 26.8.0, PostgreSQL 16, Go 1.27.2 с -race. Все перечисленные проверки прошли; длительность Go-теста около 54 секунд. Контейнеры, сеть и временные файлы этого запуска удалены автоматически. Полный браузерный SSO-сценарий остаётся отдельной проверкой.

2026-12-24: повторная проверка с PostgreSQL 19.0 (server_version_num = 190000) и Go 1.27.5 с -race прошла успешно. Длительность тестового пакета составила 39 секунд. Временный стенд удалён автоматически.
