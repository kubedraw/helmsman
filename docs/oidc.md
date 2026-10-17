# OIDC / Keycloak

SSO включается только при заданном OIDC_ISSUER. Обязательны OIDC_CLIENT_ID, OIDC_CALLBACK_URL (внешний /api/v1/auth/oidc/callback), OIDC_FRONTEND_URL (фиксированный origin UI). OIDC_CLIENT_SECRET_FILE — секрет confidential client; public client поддерживается с PKCE. В production все URL используют HTTPS. Только в development можно явно включить OIDC_ALLOW_LOOPBACK_HTTP=true для localhost.

В Keycloak создайте client с Standard flow, точным redirect URI, обязательным PKCE S256; отключите implicit flow и direct access grants. Настройте email scope и обязательную проверку email. Discovery и JWKS проверяются библиотекой go-oidc. Подписи RS256/PS256/ES256, issuer, audience, срок, nonce и azp проверяются. Состояние входа хранится в PostgreSQL 5 минут и погашается один раз; cookie HttpOnly/SameSite=Lax, Secure для HTTPS.

Новая identity (issuer, subject) получает viewer. Email не связывает существующие локальные аккаунты автоматически. Роли Keycloak не дают права administrator; членство и права назначаются в Helmsman. Смена email у провайдера не меняет локальную identity.

Callback устанавливает HttpOnly session cookie и перенаправляет на фиксированный UI /auth/complete без токена в URL. UI восстанавливает профиль через GET /api/v1/auth/session. Для frontend задайте Referrer-Policy: no-referrer и HTTPS. GET /api/v1/auth/providers сообщает доступность SSO.

Проверки: реальный RSA JWKS, code exchange/PKCE, неверные issuer/audience/nonce/azp/signature/expiry, неподтвержденный email, replay, чужой cookie и запрет связывания локального администратора по email. SSE закрывается при истечении JWT, переподключение заново проверяет авторизацию.


Callback должен использовать тот же origin, что и UI, и путь /api/v1/auth/oidc/callback: cookie состояния создается при переходе из UI. Для development пример: OIDC_FRONTEND_URL=http://localhost:3000 и OIDC_CALLBACK_URL=http://localhost:3000/api/v1/auth/oidc/callback; Next переправляет запрос auth-сервису. Не смешивайте localhost и 127.0.0.1. Измените redirect URI realm export на свой точный внешний адрес для production.

Локальный JWT после OIDC содержит текущую session_version аккаунта и проходит общую [проверку отзыва сессии](sessions.md). Смена локальной роли/пароля/email или удаление пользователя действует также на SSO-сессию Helmsman. Состояние сессии у самого провайдера этим не управляется.

BROWSER_ORIGIN должен совпадать с внешним OIDC_FRONTEND_URL. Cookie, CSRF и серверный logout описаны в [сессиях](sessions.md).
