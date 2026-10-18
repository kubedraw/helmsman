# Распределённые HTTP traces

Сервисы Go поддерживают OpenTelemetry SDK 1.47 и OTLP/HTTP protobuf. Настройки читаются cleanenv вместе с остальной конфигурацией:

| Переменная | Значение |
|---|---|
| OTEL_EXPORTER_OTLP_ENDPOINT | Пусто по умолчанию: экспорт выключен. Base URL collector, например https://collector.example.test:4318; добавляется /v1/traces |
| OTEL_TRACES_SAMPLE_RATIO | 0.1, допустимо 0..1; ParentBased sampling сохраняет согласованность цепочки |
| OTEL_EXPORT_TIMEOUT | 5s, допустимо 1s..30s |

В production разрешён HTTPS с обычной проверкой сертификата. Userinfo, query и fragment в endpoint отклоняются без вывода исходного значения. Авторизация exporter через ambient OTEL_EXPORTER_OTLP_HEADERS/OTEL_EXPORTER_OTLP_TRACES_HEADERS не используется. Закрытый collector можно разместить за TLS proxy; его credentials не должны попадать в URL.

Gateway создаёт server span и передаёт traceparent в upstream. Проверки текущей сессии/API-токена в auth наследуют этот контекст. Каждый Go-сервис имеет отдельный service.name. Логи zap получают trace_id/span_id рядом с прежним request_id. Входящий traceparent проверяет W3C propagator; opaque tracestate и baggage не передаются.

В span входят только метод, шаблон маршрута и HTTP status; service resource содержит имя, версию и среду. В query, raw path с ID, тела, Authorization, cookie и исключения с данными запроса tracing не заглядывает. Неизвестный маршрут имеет имя unmatched, а health/ready/metrics не создают spans. HTTP SSE сохраняет flush и отмену соединения.

Очередь ограничена 512 spans, batch — 128. Ошибки collector не останавливают HTTP и журналируются общим сообщением без endpoint/ответа. Shutdown даёт до пяти секунд на flush. Эта интеграция связывает HTTP-запросы между сервисами; отдельные длительные spans фоновых jobs и SQL/SSH-команд пока не добавлены.

## Развёртывание

Compose передаёт перечисленные переменные всем Go-сервисам. Для Helm задайте:

```yaml
tracing:
  endpoint: https://collector.example.test:4318
  sampleRatio: 0.1
  exportTimeout: 5s
  cidrs: ["203.0.113.8/32"]
  port: 4318
```

Адрес/CIDR примера замените фактическими. При включении обязательны CIDR collector и разрешённый порт; chart создаёт отдельную egress policy. По умолчанию дополнительного сетевого доступа нет. Требуется внешний совместимый collector; Tempo/Collector не устанавливаются этим chart.

Проверки используют настоящий OTLP protobuf endpoint: два HTTP-сервиса дают одну trace-цепочку, route IDs/query/body/cookie и opaque propagation отсутствуют в экспорте, ambient Authorization не отправляется. Отдельно проверяются настройки, потоковый ответ, panic/status, недоступный exporter и shutdown. Развёртывание проверяется для выключенного/включённого режима и отвергает неверную конфигурацию.

Основа реализации: [OpenTelemetry Go instrumentation](https://opentelemetry.io/docs/languages/go/instrumentation/) и [OTLP exporters](https://opentelemetry.io/docs/languages/go/exporters/).

## Проверка реализации

2026-10-18: все девять Go-модулей прошли Linux go test -race -tags=integration, vet и build с PostgreSQL. OTLP protobuf collector в тесте получил связанные spans двух HTTP-сервисов; проверены шаблоны маршрутов, SSE/flush, паника, недоступность collector и отсутствие query/body/cookies/Authorization/opaque baggage в экспортируемых данных. Реальный gateway proxy отдельно проверен на перенос trace context.

Golangci-lint и govulncheck прошли во всех девяти модулях. Новые зависимости закрепляют golang.org/x/net v0.60.0: [официальный отчёт об исправлении HTTP/2](https://pkg.go.dev/vuln/GO-2026-6617). Production TLS collector, фактический Tempo и background job spans остаются отдельной проверкой.
