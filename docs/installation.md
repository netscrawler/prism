# Установка и настройка

[Документация Prism](README.md)

Для локального знакомства используйте [демостенд](development.md). Для отдельного сервера подготовьте PostgreSQL, доступное для записи хранилище результатов и постоянный ключ секретов. Сборка из исходников требует Go 1.27.3, GCC с CGO и Node.js 24 LTS с npm. Выполните `task build` из корня проекта.

Токен Telegram выдаёт `@BotFather`. Для PDF, PNG и графиков в XLSX установите Chromium и при необходимости укажите `export.chromium_path`.

## CLI и конфигурация

Имя проекта в репозитории и путь Go-модуля — `prism`. Команда `task build` собирает из `cmd/prism` бинарник `bin/prism`. Примеры ниже предполагают, что бинарник находится в текущем каталоге.

### Конфигурация

Готовые примеры — [YAML](../config/config.example.yaml) и [env](../config/example.env). Для новой установки имя БД по умолчанию — `prism`. Системная служба запускается с `/etc/prism/config.yaml`. Имена переменных приложения начинаются с `PRISM_`.

Для запуска и `config validate` флаг `-config` задаёт путь к файлу. Без флага сервис смотрит `PRISM_CONFIG_PATH`, затем `./config.yaml`. Явно указанный файл должен существовать. Если путь не задан и стандартного файла нет, настройки берутся из окружения.

Значения окружения переопределяют YAML. Перед чтением YAML сервис подгружает `.env` **из рабочего каталога** для переменных, которых ещё нет в окружении. Если в качестве основного файла передан `-config example.env`, переменные из него получают приоритет.

**Управление конфигурацией через CLI**

```bash
# Проверить существующий конфиг
./prism config validate -config config.yaml

# Создать пример конфигурации (YAML или ENV)
./prism config create -format yaml -out config.yaml
./prism config create -format env -out .env

# Обновить/нормализовать структуру конфига
./prism config update -config config.yaml
```

**Перед `config update` сделайте копию файла.** Команда требует явный `-config` и записывает эффективные настройки, включая секреты из окружения. Для обновления старой установки сначала [перенесите имена переменных](system/prism.md).

### Первый администратор ЛК

При первой установке накатите [схему v2](system/v2-release.md#подготовка-v2), включите `web.enabled`, задайте `web.public_origin` и `storage.path`. Если таблица учёток пуста, передайте начальный пароль пользователя `admin` через `PRISM_BOOTSTRAP_ADMIN_PASSWORD`. Пример для Bash без записи пароля в историю команд.

```bash
(
    read -rs -p 'Начальный пароль admin: ' PRISM_BOOTSTRAP_ADMIN_PASSWORD
    echo
    export PRISM_BOOTSTRAP_ADMIN_PASSWORD
    exec ./prism run -config config.yaml
)
```

Пароль должен содержать 12–128 символов и занимать до 512 байт. При первом входе смените его через `POST /api/v1/auth/password`. Удалите начальный пароль из источника окружения. Если учётки уже есть, переменная ничего не меняет. Заранее создайте второго локального администратора для восстановления доступа.

### Запуск приложения

```bash
# Основной запуск
./prism run -config config.yaml

# Упрощенный запуск (совместимость)
./prism -config config.yaml
```

## Деплой

Релиз автоматизирован через Ansible — см. [`deploy/README.md`](../deploy/README.md). Поддерживаются два способа запуска
на сервере поверх одного и того же бинарника:

```bash
# Systemd-сервис на сервере
ansible-playbook -i deploy/ansible/inventory.ini deploy/ansible/deploy-systemd.yml

# Docker-контейнер на сервере (docker compose)
ansible-playbook -i deploy/ansible/inventory.ini deploy/ansible/deploy-docker.yml
```

Продовый PostgreSQL должен быть развёрнут отдельно — деплой его не поднимает.

- В контейнере Chromium и шрифт Liberation Sans установлены для рендера отчётов. Для запуска Chromium политика контейнера должна разрешать создание пространств имён, используемых его песочницей.
