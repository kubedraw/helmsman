# Пользовательские сессии

Браузер входит через POST /api/v1/auth/session и получает HttpOnly cookie. JSON содержит только user (id, email, role, expires_at) и csrf_token; JWT не возвращается браузерному JavaScript. GET /api/v1/auth/session восстанавливает профиль после перезагрузки. DELETE этого пути отзывает текущую сессию в БД, затем очищает cookie.

JWT браузера содержит случайный jti и текущую session_version пользователя. Миграция 000011 создаёт browser_sessions; доступ требует действующей записи, совпадающей версии и срока. Повторный вход с имеющейся cookie заменяет предыдущую сессию. Logout одной сессии не затрагивает другие устройства. Скопированный JWT после logout отклоняется также в Authorization: Bearer.

Cookie имеет Path=/, HttpOnly, SameSite=Lax и не содержит Domain. Для HTTPS используются Secure и имя __Host-helmsman_session. Development HTTP на loopback использует helmsman_session. Срок cookie совпадает со сроком JWT. Одновременно разрешены 20 действующих браузерных сессий аккаунта; проверка лимита сериализована в PostgreSQL. Просроченные сессии и записи прежних версий удаляются при следующем входе.

## Origin и CSRF

BROWSER_ORIGIN — внешний origin UI без пути: схема, hostname и порт. В development по умолчанию http://localhost:3000; в production значение обязательно и требует HTTPS. Заголовки Forwarded/X-Forwarded-Host не задают доверенный origin.

Для браузерного входа нужны точный Origin, application/json и X-Helmsman-CSRF: login. Любые изменения с авторизацией через cookie, включая logout, требуют тот же Origin и заголовок X-Helmsman-CSRF со значением из профиля. Токен вычисляется HMAC-SHA-256, привязан к конкретному JWT и сравнивается за постоянное время. Чужой origin, отсутствие/подмена токена и Sec-Fetch-Site: cross-site отклоняются с 403. Неоднозначные session cookies и попытка положить CLI credential или обычный bearer JWT без jti в cookie отклоняются.

Next.js передаёт Cookie, Origin и CSRF-заголовки, сохраняет несколько Set-Cookie и no-store; SSE и скачивания также используют cookie. Браузер обращается только к своему /api/v1. HELMSMAN_API_URL остаётся серверной настройкой proxy. Профиль и CSRF-токен хранятся только в памяти UI; старый helmsman_token удаляется из localStorage без импорта. BroadcastChannel и повторная проверка при фокусе синхронизируют вкладки. Запоздалый ответ не отменяет новый вход.

Основание защиты: [OWASP CSRF Prevention](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html) и [Session Management](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html). HttpOnly уменьшает раскрытие credential, но не предотвращает действия уже исполняемого вредоносного JavaScript.

## OIDC и совместимость CLI

OIDC callback устанавливает такую же cookie и перенаправляет на /auth/complete без JWT во fragment, query или JSON. Сохраняются PKCE, nonce, одноразовый state и cookie проверки callback. OIDC_FRONTEND_URL должен соответствовать BROWSER_ORIGIN.

POST /api/v1/auth/login сохраняется для явного bearer-входа CLI/интеграций; браузер его не использует. API-токены CLI остаются отдельными credentials со своими scopes, сроком и отзывом. Authorization: Bearer не требует cookie-CSRF, поскольку не отправляется браузером автоматически. Управление браузерной сессией требует cookie и не принимает bearer вместо неё.

## Общий отзыв аккаунта и межсервисная проверка

Каждый защищённый запрос проверяет подпись, issuer, audience, срок и claims, затем auth сверяет ID, роль, email и session_version с текущим пользователем; для браузера также проверяется jti. Это выполняют gateway и каждый backend-сервис. Положительные результаты не кешируются.

Миграция 000010 и триггер увеличивают session_version при изменении роли, хеша пароля или email, включая прямой SQL. Возврат прежней роли/пароля не восстанавливает JWT. Удаление пользователя также отзывает сессии. Изменение только updated_at не отзывает их. Оператор может отозвать все пользовательские JWT аккаунта параметризованным запросом:

~~~sql
UPDATE users SET session_version = session_version + 1 WHERE id = $1;
~~~

Версию нельзя уменьшать. Этот счётчик не отзывает API-токены CLI; их resolver читает текущую роль. AUTH_INTERNAL_URL указывает всем сервисам на auth. Внутренний POST /internal/sessions/verify закрыт на gateway и требует служебную подпись с отдельной audience, случайным jti, сроком 10 секунд и привязкой к хешу credential. Ответ подписан с другой audience и привязан к конкретной подписи запроса; повтор ответа от другого запроса не подходит.

JWT_SECRET доступен только доверенным сервисам. Защищайте внутренний трафик TLS и сетевой изоляцией. Таймаут обращения к auth — 5 секунд. Внутренние проверки имеют отдельный ограниченный бюджет в четыре раза больше HTTP_RATE_PER_MINUTE/HTTP_RATE_BURST и не расходуют лимит попыток входа.

## Запуск и границы

Compose задаёт origin по FRONTEND_PORT (по умолчанию http://localhost:3001). Для отдельного pnpm dev на порту 3000 запустите backend с BROWSER_ORIGIN=http://localhost:3000. Не смешивайте localhost и 127.0.0.1. Helm по умолчанию задаёт https://<ingress.host>; при другом внешнем адресе укажите http.browserOrigin.

Обновите auth, gateway и все сервисы вместе; применяются автоматические миграции. Миграция 000011 один раз увеличивает session_version существующих аккаунтов и отзывает прежние пользовательские JWT, включая ранее сохранённые в localStorage. Пользователям и CLI с JWT потребуется повторный вход; opaque API-токены не отзываются. Нельзя рассчитывать на защиту cookie/CSRF в старых экземплярах. Сохраните резервную копию БД перед обновлением.

Logout подтверждается только после записи в БД. При отказе auth/БД возвращается 503: cookie и профиль не удаляются, UI показывает ошибку и позволяет повторить выход. 401 очищает локальный профиль. Уже авторизованный запрос не прерывается задним числом; открытый SSE закрывается не позже существующего лимита в одну минуту и заново проверяет сессию при переподключении. Logout не отменяет выполняющееся серверное задание.
