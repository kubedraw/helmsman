# Генерация установочного пакета

POST /api/v1/generate формирует один воспроизводимый пакет для новой установки Kubernetes на подготовленных оператором Linux VM. Генератор не создаёт VM, не подключается к Proxmox и не запускает SSH-команды. Целевая среда первого испытания — будущий локальный Proxmox с Ubuntu/Debian VM, systemd и архитектурой amd64/arm64.

## API и файлы

OpenAPI 1.4.0 описывает GenerateResponse: bundle_version, topology_hash, catalog_revision, artifacts, steps и warnings. Artifact содержит относительный path, content, mode, kind, node_id и sha256. GenerationStep содержит ID, целевой IP, узел, scope, стадию, зависимости и путь сценария. Пустые коллекции возвращаются как [].

topology_hash вычисляется по эффективному графу: порядок узлов/связей нормализован, применены defaults каталога, числовые настройки приведены к целым строкам, версии — к единому виду. Координаты, масштаб и отображаемые подписи редактора не влияют на установку. Kubernetes-метки узлов влияют на ревизию.

manifest.json содержит ревизию, каталог, план, предупреждения и опись файлов с SHA-256/правами. Он не содержит собственной контрольной суммы. kubeadm_config, provision_script и join_script остаются совместимыми полями ответа и равны содержимому соответствующих канонических файлов. Отдельного генератора для них нет.

| Каталог/файл | Назначение |
| --- | --- |
| hosts/HOST/prepare.sh | ОС, hostname, пакеты, runtime, swap, sysctl и зависимости |
| hosts/HOST/kubeadm-init.yaml | Конфигурация bootstrap, ClusterConfiguration и kubelet |
| hosts/HOST/kubeadm-join.yaml.in | Индивидуальная конфигурация присоединения |
| hosts/HOST/init.sh, join.sh | Запуск kubeadm с конфигурацией этого узла |
| hosts/HOST/refresh-join.sh | Обновление временных join-данных на bootstrap |
| hosts/HOST/etcd.sh | Статический pod внешнего etcd и отдельный kubelet |
| hosts/HOST/lb.sh | TCP-прокси и VIP failover |
| cluster/COMPONENT/ | Версии Helm, values, манифесты и установка компонента |
| pki/, operator/generate-pki.sh | Открытые шаблоны сертификатов и создание приватной PKI оператором |
| lib/common.sh, run.sh | Общие проверки и вызов разрешённых действий |
| README.md, manifest.json | Инструкция именно для этого графа и план установки |

Сценарии имеют права 0700; конфигурации kubeadm — 0600. Go-шаблоны всегда формируют LF, включая Windows checkout. Пакет не содержит паролей, токенов, приватных ключей или kubeconfig.

## Интерфейс

Generate artifacts доступна editor/admin после актуального успешного анализа. Консоль показывает Output, Installation order и Files. План содержит подготовку каждого физического хоста, PKI при необходимости, init/join, компоненты и заключительную проверку. Можно открыть файл через шаг, скопировать/скачать его или выбрать Download bundle.

Перед показом пакет проверяется: относительные пути, уникальность файлов, SHA-256, соответствие manifest, узлы и зависимости стадий, совпадение совместимых полей ответа. Повреждённый ответ не становится доступным для экспорта. TAR сохраняет точные байты, права и относительные пути; фиксированные даты делают скачивание воспроизводимым. Лимит клиента — 10 000 файлов и 32 MiB содержимого.

Ошибка установки настроек из /generate отображается в Inspector с request_id; изменение графа делает старые ошибки и файлы неактуальными. UI не показывает успешное исполнение: серверное выполнение графа ещё не подключено.

## Подготовка VM и порядок

Для первого испытания оператор создаёт VM, назначает им указанные в графе IP, диски и доступ в Интернет. Установщик поддерживает новую Ubuntu/Debian с systemd. CPU и память worker — проверяемые минимумы, а не команда создания VM; память сравнивается с MemTotal в десятичных GB. После изменения графа существующая установка не обновляется автоматически.

1. Сгенерировать и скачать пакет, распаковать на подходящие VM с сохранением прав.
2. При внешнем etcd, registry или Grafana создать PKI/пароли на доверенной Linux-машине оператора с OpenSSL.
3. Передать каждому хосту только нужные секреты. Подготовить хосты.
4. Установить LB и все внешние etcd-члены.
5. Выполнить init на bootstrap. Установить CNI и присоединить остальные control-plane по стадиям.
6. Передать актуальные join-данные workers и присоединить их.
7. Установить кластерные компоненты в порядке manifest. Registry/monitoring при наличии storage зависят от его готовности.
8. Выполнить cluster finalize: Ready узлов, CoreDNS и масштабирование Cilium operator для HA.

Примеры внутри распакованного пакета:

    sudo bash run.sh cp-01 prepare
    sudo bash run.sh cp-01 init
    sudo bash run.sh cluster cni
    sudo bash run.sh cluster finalize

Сначала выполните все prerequisites соответствующего шага. Кластерные сценарии запускаются на bootstrap с /etc/kubernetes/admin.conf. Действие prepare проверяет наличие объявленного IP. Существующая установка другой ревизии, уже выполненный init/join и существующий etcd не перезаписываются. Непустой каталог данных etcd также отклоняется.

HA Template требует 8 физических VM: 3 control-plane, 3 workers и 2 LB. etcd по умолчанию stacked. Для проверки отказа физической машины нужны независимые машины Proxmox: несколько VM и разные labels на одном гипервизоре позволяют испытать отказы VM, но не устраняют отказ гипервизора.

## Init/join и TLS

В kubeadm-конфигурацию попадают выбранные IP, hostname, версия Kubernetes, CRI socket, Pod/Service CIDR и DNS domain. failureDomain становится topology.kubernetes.io/zone; role worker — helmsman.io/workload-role. API Node.labels поддерживает дополнительные корректные Kubernetes-метки; конфликт с управляемой зоной/ролью/storage и запрещённые системные метки отклоняются.

Init использует kubeadm --config, а не print init-defaults. Токен создаётся при исполнении, срок — два часа. SHA-256 вычисляется по публичному ключу CA. В HA выполняется upload-certs с отдельным certificate key. state/join.env содержит эти данные и topology_hash, создаётся с правами 0600 и не входит в скачанный пакет.

Передать файл по доверенному каналу на каждый joining-host и установить:

    sudo install -o root -g root -m 0600 transferred-join.env /var/lib/helmsman/join.env
    sudo bash join.sh TARGET_HOSTNAME /var/lib/helmsman/join.env

Парсер проверяет владельца, права, ревизию, формат и повторы полей. Файл не исполняется через source/eval. Каждый join использует свой IP, имя и runtime. Обновление истёкших данных:

    sudo bash run.sh cp-01 refresh-join

Внешний etcd получает CA, серверные/peer/healthcheck сертификаты, HTTPS initial-cluster и собственный dataDir. Control-plane получают только CA и клиентский сертификат/ключ; закрытый ключ CA остаётся у оператора. PKI сохраняется при повторном вызове; несовпадающие ключи или истекающие сертификаты отклоняются.

## Runtime и компоненты

| Компонент | Что учитывается |
| --- | --- |
| containerd | 2.4.1, runc 1.5.2, upstream SHA-256, systemd cgroups и unit |
| CRI-O | Репозиторий minor выбранного Kubernetes, systemd cgroups, unix:///var/run/crio/crio.sock |
| Kubernetes | Точные patch-пакеты выбранной версии, apt hold и packages.lock |
| CNI | Provider/version, CIDR, VXLAN/IPIP/native; Calico CRDs и operator, Cilium Kubernetes IPAM |
| LB | Физические memberIps по числу реплик, отдельный VIP/prefix/interface, TCP backend каждого control-plane и Keepalived unicast |
| Ingress | Traefik version/replicas, anti-affinity, NodePorts 30080/30443; none/manual/cert-manager TLS |
| Storage | Longhorn version/replicas, worker-зависимости и метки дисков, reclaim, StorageClass и cluster-data PVC capacity GiB |
| DNS | Domain в kubeadm, число CoreDNS replicas и anti-affinity |
| Registry | Harbor/distribution/Zot, hostname, HTTPS NodePort, TLS/пароль и постоянное либо ephemeral хранилище |
| Monitoring | kube-prometheus/VictoriaMetrics/Grafana+Loki, retention, storage и runtime admin-password; Alloy фильтрует pods по своему узлу |

Keepalived координирует VIP. При выборе engine=keepalived TCP-прокси предоставляет HAProxy. engine=nginx использует stream module. LB IP не могут пересекаться с хостами, VIP, Pod/Service CIDR или быть адресом сети/broadcast объявленной подсети. В HA нужно выделить отдельный IP каждой реплике LB; новые поля показываются в Inspector из каталога.

Registry port теперь означает HTTPS NodePort 30000–32767, default 30500. Старое сохранённое 5000 нужно явно исправить. Hosts доверяют созданной registry CA и получают запись имени на первый worker IP; конфликтующая существующая запись /etc/hosts отклоняется. imagePullSecrets/права проектов registry настраивает оператор.

TLS cert-manager использует закреплённый v1.21.2 и самоподписанный сертификат лаборатории. Kubernetes 1.37 требует manual/none до обновления проверенного cert-manager. Для manual оператор передаёт сертификат/ключ выбранного tlsDomain. Репликация registry/monitoring и production PKI требуют отдельной разработки; предупреждения сохраняются в пакете.

Транспорт загрузки — HTTPS; containerd/runc/CNI plugins 1.9.1/Helm v3.22.0 проверяются по upstream SHA-256. CRI-O patch зависит от подписанного minor-репозитория, установленная версия записывается в packages.lock. Helm charts закреплены: Harbor 1.19.2, kube-prometheus-stack 92.2.0, VictoriaMetrics stack 0.95.1, Loki 7.3.0, Grafana 13.4.0 и Alloy 1.13.1. Версии Calico/Cilium/Traefik/Longhorn берутся из каталога.

## Проверки и границы

Go-тесты проверяют детерминированность, контракт, контрольные суммы, порядок, все варианты компонентов, параметры узлов, метки, ошибки и Bash-синтаксис. Linux-тесты исполняют парсер join-данных, генерацию OpenSSL PKI и защиту непустого каталога etcd. Frontend проверяет целостность пакета и восстановление TAR стандартным tar; браузерные тесты проверяют скачивание, отказ при повреждении и ошибки полей.

В изолированной проверке kubeadm 1.36.5 принял 90 конфигураций; dry-run создал манифесты external etcd. Helm v3.22.0 проверил 10 вариантов charts и Calico CRDs. Docker Distribution 3.1.2 и Zot 2.1.22 запущены с сгенерированным TLS/auth: сертификат проверен, верные credentials приняты, ошибочные отклонены. HAProxy, Nginx и Keepalived приняли конфиги; PKI создаётся и повторно используется настоящим OpenSSL. Через настоящий gateway/PostgreSQL и UI скачаны и сверены все 44 файла HA-пакета.

Полная установка ОС-пакетов, реальный init/join, сетевое взаимодействие, VIP failover и запуск workloads требуют Linux VM. Такой кластер пока не запускался: Proxmox у пользователя ещё нет. Следующий интеграционный этап — установка минимального кластера, затем HA-испытания и SSH jobs. Требуемые сети/порты, доверенные SSH host keys, диски и размещение VM подготавливает оператор.


## Сохранение по ревизии проекта

Generate artifacts остаётся просмотром текущего черновика. Для сохранения пакета откройте Packages после Save project: сервер генерирует из project_revisions и сохраняет точные байты архива с project.id/revision в manifest. Такой пакет доступен по ID и не меняется при последующей правке проекта или генератора. [Библиотека пакетов и API](project-bundles.md).
