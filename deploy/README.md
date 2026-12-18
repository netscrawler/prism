# Деплой Prism

Автоматизирует релиз, который раньше делался вручную через `task deploy`
(сборка → `scp` бинарника → ручной рестарт на сервере). Поддерживаются два
способа запуска на сервере — выберите один, оба используют один и тот же
бинарник, собранный локально через `task docker-run`.

Оба плейбука перезаписывают `/etc/prism/config.yaml` из
`ansible/templates/config.yaml.j2`. До перехода сохраните рабочую конфигурацию,
перенесите настройки из прежнего `group_vars/production.yml` в
`group_vars/production/main.yml` и проверьте результат шаблонизации.
Укажите действующее имя базы в `vault_database_name`, токен Prism Bot — в
`vault_telegram_token`. Шаблон не переносит настройки личного кабинета,
хранилища и шифрования автоматически. Если они используются, до запуска
сохраните их в шаблоне со ссылками на Vault или подключите прежнее окружение
под новыми именами, включая исходный ключ `PRISM_SECRETS_KEY`. Для Docker
также подключите прежний каталог артефактов. Остановите старый экземпляр
перед первым запуском Prism.

## Подготовка (один раз)

1. Создайте `ansible/inventory.ini` из примера и заполните реальным адресом
   и пользователем сервера (файл гитигнорен, как и `vault.yml`):
   ```bash
   cp deploy/ansible/inventory.ini.example deploy/ansible/inventory.ini
   ```
2. Заполните несекретные поля в `ansible/group_vars/production/main.yml`,
   включая адреса SMB и SMTP. Подключения к источникам управляются через API.
3. Создайте секреты:
   ```bash
   cd deploy/ansible
   cp group_vars/production/vault.yml.example group_vars/production/vault.yml
   # заполните реальными паролями/токенами
   ansible-vault encrypt group_vars/production/vault.yml
   ```

## Systemd (бинарник напрямую на сервере)

```bash
cd deploy/ansible
ansible-playbook --ask-vault-pass deploy-systemd.yml
```

Плейбук собирает `bin/prism`, кладёт его в
`{{ release_path }}/releases/<timestamp>/`, переключает симлинк `current`,
устанавливает или обновляет `prism.service` и перезапускает его. Для отката
к предыдущему выпуску Prism переключите `current` на один из последних
`keep_releases` каталогов в `releases/` и выполните `systemctl restart prism`.

## Docker (контейнер на сервере)

```bash
cd deploy/ansible
ansible-playbook --ask-vault-pass deploy-docker.yml
```

Собирает `bin/prism`, упаковывает его в образ по `deploy/Dockerfile`,
передаёт образ и `deploy/docker-compose.yaml` на сервер и поднимает через
`docker compose up -d --force-recreate`. Продовый PostgreSQL не разворачивается — ожидается,
что он уже доступен по адресу из `vault.yml`.

## Локальная проверка Docker-образа без Ansible

Подготовьте `/etc/prism/config.yaml` с правами `0640` и отдельной группой
для чтения конфигурации. Не используйте для этой группы `root`.

```bash
task docker-run
docker build -f deploy/Dockerfile -t prism:local .
PRISM_IMAGE_TAG=local PRISM_CONFIG_GID=$(stat -c %g /etc/prism/config.yaml) \
  docker compose -f deploy/docker-compose.yaml up
```

## Вне рамок

- Продовый PostgreSQL и применение SQL-миграций (`migrations/init.sql/`) —
  не автоматизированы, применяются отдельно до деплоя.
- Секреты — только через `ansible-vault`, ничего не коммитить в открытом виде.
