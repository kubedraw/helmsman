# Локальный Proxmox

Конфигурация deployments/terraform/proxmox рассчитана на отдельные Ubuntu 24.04 VM в вашем будущем Proxmox. Она создаёт VM и сеть гостя; установка Proxmox на физическую машину остаётся отдельным шагом. В облаке ресурсы не создаются.

Нужны Proxmox VE 9.x, bridge с доступом в интернет, свободные IP/VM ID, хранилища для import, snippets и дисков, доверенный HTTPS сертификат API. Для первого стенда: 2 vCPU/4 GiB/32 GiB control-plane и 2 vCPU/2 GiB/32 GiB worker, плюс запас памяти для Proxmox. VM на одном физическом узле имеют одну failure_domain; это не проверка физической HA.

Provider bpg/proxmox зафиксирован на 0.114.0; файл lock содержит checksums. [Документация provider](https://bpg.sh/docs/). Ubuntu образ фиксирован датой 20260926 и SHA256; контрольная сумма сверена с подписанным manifest Ubuntu. [Образы Ubuntu](https://cloud-images.ubuntu.com/noble/20260926/).

## Подготовка

1. Скопируйте example.tfvars.json в terraform.tfvars.json, задайте адрес API, имена Proxmox nodes, bridge/datastores, свободные адреса и VM ID. Подставьте **публичный** Ed25519 ключ. Private key хранится у оператора и executor, не передаётся Terraform.
2. Создайте API-токен с минимальными правами на выбранные VM и хранилища. Скачивание через API также требует Sys.Audit/Sys.Modify и Datastore.AllocateTemplate; сверяйте права с вашей версией Proxmox. Секрет передайте через PROXMOX_VE_API_TOKEN, без записи в tfvars.
3. Проверьте сертификат API через доверенную консоль и добавьте CA в доверенные сертификаты оператора. insecure=false зафиксирован в конфигурации. Не включайте TF_LOG с credentials.
4. Инициализируйте и подготовьте public cloud-init snippets:

```bash
cd deployments/terraform/proxmox
terraform init
terraform fmt -check -recursive
terraform validate
terraform test
cd ../../..
node scripts/prepare-proxmox-cloudinit.mjs deployments/terraform/proxmox/terraform.tfvars.json
```

Файлы появляются в tmp/proxmox-cloud-init. Перед apply поместите каждый helmsman-<имя>.yaml в snippets storage **на соответствующем node** через доверенную консоль или SSH с заранее проверенным known_hosts и StrictHostKeyChecking=yes. Для default local путь /var/lib/vz/snippets; для другого datastore найдите его реальный путь в Proxmox. Используется явный user_data_file_id; Terraform не подключается к Proxmox по SSH. Это исключает доверие неизвестному SSH host key внутри provider. Snippets содержат public key, создают пользователя helmsman с sudo, запрещают password/root SSH, ставят qemu-guest-agent. [Cloud-init в Proxmox](https://bpg.sh/docs/guides/cloud-init/).

## Создание и подключение

```bash
cd deployments/terraform/proxmox
terraform plan -out=lab.tfplan
terraform apply lab.tfplan
terraform output -json inventory_draft > ../../../tmp/inventory-draft.json
```

Проверьте plan до apply. prevent_destroy блокирует случайное удаление; изменение VM ID или имени требует отдельного решения оператора. State, tfvars и планы исключены из Git; храните state в защищённом backend с locking и backup.

Дождитесь cloud-init status --wait в каждой VM. Через **Proxmox console** получите публичный SSH host key и его fingerprint:

```bash
sudo cat /etc/ssh/ssh_host_ed25519_key.pub
sudo ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub -E sha256
```

Добавьте проверенные ключи в known_hosts, fingerprint в host_key_sha256, UUID разрешённых пользователей/команд в allowed_users/allowed_teams. Пустые поля draft намеренно не позволяют включить executor. Заполните пути к key_file и known_hosts_file внутри runtime mount. Не используйте ssh-keyscan как единственное подтверждение личности.

В UI укажите те же IP и failureDomain=node, сохраните граф, выполните симуляцию, затем установку. Для HA нужны независимые физические failure domains и соответствующая топология. Развёртывание в Proxmox ещё нужно проверить после его появления; terraform validate/test выполняются без реального API.
