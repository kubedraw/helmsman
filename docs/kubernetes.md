# Kubernetes и Helm

Исходник ресурсов — deployments/helm/helmsman. deployments/kubernetes/helmsman.yaml — сгенерированный пример с выключенным исполнением. Изменяйте chart, затем выполняйте HELM_BIN=<путь> node scripts/check-deployments.mjs --write; CI проверяет соответствие, безопасные defaults и обе конфигурации. См. [Helm templates](https://helm.sh/docs/chart_template_guide/).

Требуются готовый Kubernetes, CNI с NetworkPolicy, ingress controller с TLS и внешняя PostgreSQL. Не устанавливайте управляющий Helmsman внутрь кластера, который он сейчас создаёт: он должен оставаться доступным при его отказе. Соберите и опубликуйте собственные образы по [operations](operations.md).

1. Создайте namespace из deployments/kubernetes/namespace.yaml.
2. Подготовьте существующий Secret helmsman-app с jwt_secret, db_password, ca.crt (доверенный CA БД). Используйте файлы, kubectl create secret generic … --from-file=… или внешний secrets controller. Сохраните secrets вне Git.
3. В локальном values.production.yaml задайте images.repository/tag, database.host/user/name/cidrs, existingSecret, ingress.enabled/host/tlsSecret/controllerNamespace. NetworkPolicy для PostgreSQL должна соответствовать адресу БД, включая NAT вашего CNI.
4. Для OIDC укажите HTTPS issuer, frontendUrl, clientId и oidc.cidrs/port. Если client confidential, добавьте ключ client secret в существующий Secret и задайте clientSecretKey. Callback вычисляется из frontendUrl; его точное значение добавьте в Keycloak client.
5. Для SSH включите execution.enabled, укажите inventorySecret и execution.hostCidrs/sshPort. В Secret находятся inventory.json, known_hosts и private key; пути внутри JSON — /run/helmsman/inventory/<имя>. Права 0440 и fsGroup 65532 позволяют чтение без root. Публичные ключи хостов предварительно сверяются через доверенную консоль; allowDevelopment в production запрещён.
6. Проверьте рендеринг и установите:

```bash
helm lint deployments/helm/helmsman -f values.production.yaml --strict
helm template helmsman deployments/helm/helmsman -n helmsman -f values.production.yaml > rendered.yaml
kubectl apply --dry-run=server -n helmsman -f rendered.yaml
helm upgrade --install helmsman deployments/helm/helmsman -n helmsman -f values.production.yaml --wait --timeout 5m
```

Migration Job запускается pre-install/pre-upgrade и завершается до обновления workloads. При уже действующем default-deny убедитесь, что Job с component=migrate имеет доступ к БД/DNS; policy chart разрешает его в пределах release. Два replicas, PDB и rolling update уменьшают простои, но не заменяют распределение узлов и устойчивую БД. Кластерный PID limit настройте на уровне kubelet. Контейнеры не имеют Kubernetes API credentials.

Ingress направляет браузерные запросы через frontend; API gateway остаётся ClusterIP. Для другого ingress controller перенесите настройки body limit/SSE buffering/timeouts. DNS policy рассчитана на CoreDNS с k8s-app=kube-dns; при иных labels измените selector. Сетевые правила ограничивают SSH и OIDC указанными CIDR.

metrics.enabled требует CRD Prometheus Operator. Задайте labels под serviceMonitorSelector/ruleSelector вашего Prometheus и monitoring namespace. ServiceMonitor собирает внутренние /metrics, PrometheusRule сигнализирует недоступность и повышенные 5xx. [API Prometheus Operator](https://prometheus-operator.dev/docs/api-reference/api/). Запросы Grafana: rate(helmsman_http_requests_total[5m]), histogram_quantile(0.95,sum by(le,route)(rate(helmsman_http_request_duration_seconds_bucket[5m]))), helmsman_jobs и helmsman_host_reservations. Вывод логов направляйте из stdout в ваш collector; tracing через X-Request-ID сохраняет связь frontend → gateway → backend.

Для kubectl без Helm сначала выполните migration Job и дождитесь Complete, затем примените остальные сгенерированные ресурсы в namespace helmsman. Пример содержит адрес БД и registry для замены; отдельного production Secret в репозитории нет.
