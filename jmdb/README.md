# jmdb

Один бинарник для PostgreSQL, ClickHouse и SQLite: компактная схема, запросы, запись,
диагностика. Вывод рассчитан на контекст агента — строки, а не таблицы с рамками.

```sh
jmdb connect shop.db
jmdb snap
jmdb q "SELECT * FROM users WHERE role = 'admin'"
```

## Установка

```sh
nix profile install github:JMarkin/agent-tools#jmdb   # или nix build .#jmdb
gh release download --repo JMarkin/agent-tools --pattern 'jmdb-*-linux-amd64.tar.gz'
```

Модуль: `programs.jmdb.enable = true;` — есть и для home-manager, и для NixOS. Остальные
платформы и архивы — [releases](https://github.com/JMarkin/agent-tools/releases).

`CGO_ENABLED=0`, внешних библиотек нет. Драйвер выбирается по URL или расширению
(`shop.db` → SQLite, `postgresql://…` → PostgreSQL, `clickhouse://…` → ClickHouse).

## Подключения

```sh
jmdb connect "postgresql://user:pass@localhost:5432/shop" --as pg
jmdb use pg
jmdb status
export JMDB_URL="postgresql://user:pass@host/db"   # без connect
```

Коннекты хранятся в `.jmdb/config.toml` (TOML). Порядок поиска: `--config`, затем
`JMDB_CONFIG`, затем `.jmdb/config.toml` в текущем каталоге, затем
`$XDG_CONFIG_HOME/jmdb/config.toml`, затем `~/.config/jmdb/config.toml`, затем
`~/.jmdb/config.toml` (старое место).

### Переход с `connections.json`

Старый `connections.json` не читается. Пока он лежит в одном из мест поиска, любая
команда, которой нужен коннект, падает с `error:no_conn|previous-format store …`
и кодом 3. Порядок шагов важен: пока старый файл на месте, `jmdb connect` падает так же.

```sh
mv .jmdb/connections.json .jmdb/connections.json.bak
jmdb connect "<url>" --as <alias>        # по одному на алиас, --readonly если запись была только на чтение
rm .jmdb/connections.json.bak
```

### Только чтение

```sh
jmdb connect "postgresql://user:pass@host:5432/shop" --as prod --readonly
```

Флаг пишет `readonly = true` в таблицу `[connections.<alias>]`. Поле необязательное: без него коннект
пишущий, повторный `connect` без флага сохраняет значение, `--readonly=false` его снимает,
ручная правка файла работает так же. Запись отбивает сам движок — транзакция только на
чтение в PostgreSQL, `mode=ro` и `query_only` в SQLite, настройка `readonly=1` в ClickHouse,
так что `SET default_transaction_read_only = off`, `PRAGMA query_only=OFF` и `SET readonly = 0`
не помогают. Отказ выглядит так и выходит кодом 12:

```text
error:sql_error|connection "prod" is read-only by configuration in "/home/u/.config/jmdb/config.toml"
  > ERROR: cannot execute INSERT in a read-only transaction (SQLSTATE 25006)
```

`jmdb status` добавляет четвёртое поле `readonly` только такому коннекту; вывод пишущего
не меняется. Два ограничения: на read-only PostgreSQL состояние сессии между запросами не
сохраняется (`SET search_path = …; SELECT …` не сработает), а SQLite `ATTACH '<другой файл>'`
открывает тот файл на запись. `JMDB_URL` задаёт коннект без записи в конфиге — он никогда не
бывает read-only.

## Конфиг

```sh
jmdb config                        # он же config show: путь и все значения с источником
jmdb config path                   # только путь, ничего не создаёт
jmdb config set connections.prod.url="postgresql://user@host:5432/shop"
jmdb config unset connections.prod.readonly
jmdb config init                   # вопросы про URL и алиас, файл пишет только он
jmdb config edit                   # $VISUAL/$EDITOR; комментарии и порядок остаются
jmdb config show --global          # пользовательский файл, --local — ./.jmdb/config.toml
jmdb auth status                   # откуда возьмётся пароль, без значения
```

`config show` печатает первой строкой `path = <путь>`, дальше ключи по алфавиту в виде
`key = value # origin`, где origin — `file`, `default`, `env` или `flag`. Пароль печатается
как `<masked>`: ни префикса, ни длины. Файла нет — вывод строится на дефолтах, код 0.
`--global` и `--local` вместе — ошибка использования.

`config set` принимает пачку `k=v` и применяет её целиком или никак. Запись пересобирает
файл, поэтому комментарии и порядок ключей теряются. `config edit` их сохраняет.

Пароль коннекта берётся по порядку: пароль в URL (явный), затем keyring, затем
`JMDB_<ALIAS>_PASSWORD`. Keyring — это `rbw` (service `jmdb`, account — алиас), а на macOS
после него `security`. Заблокированное хранилище инструмент не разблокирует: `auth status`
показывает `locked`, а выполнение идёт дальше по переменной окружения и файлу. `auth status`
перечисляет все источники со статусом (`selected`, `unavailable`, `locked`,
`not applicable (untrusted config)`, `not tried`) и ни одного значения.

### Ссылки на секреты

`connections.<имя>.url` принимает ссылку на полный URL соединения.
`JMDB_URL` остаётся буквальным URL, без раскрытия ссылок.

Синтаксис: `{{env:NAME}}`, `{{keyring:SERVICE/ACCOUNT}}`,
`{{vault:MOUNT/PATH#FIELD}}` или `{{vault.dev:MOUNT/PATH#FIELD}}`.
В keyring разделитель — первый `/`; аккаунт может содержать `/`.
Ссылка занимает всё значение. Вложенное раскрытие и подстановка внутри строки
не поддерживаются. `#FIELD` обязателен; версия KV задаётся в конфиге.
Начало `{{{` экранирует скобку: `{{{env:NAME}}` даёт литерал `{{env:NAME}}`.

Ссылки работают только из доверенного конфига: явный путь через `--config`
или переменную пути инструмента, пользовательский XDG/домашний конфиг.
Автоматически найденный проектный файл не получает секреты из окружения,
keyring или Vault; он не может объявлять доступные бэкенды `[vault.*]`.

Пример фрагмента доверенного конфига:

```toml
[connections.prod]
url = "{{vault:kv/databases/prod#url}}"

[vault]
address = "https://vault.example.com"
namespace = "team"
kv = 2
timeout = "5s"

[vault.backends.dev]
address = "https://vault-dev.example.com"
kv = 1
timeout = "5s"
```

`vault:` выбирает `[vault]`; `vault.dev:` — `[vault.backends.dev]`.
У каждого бэкенда свои `address`, `namespace`, `kv`, `timeout`, `ca_file`.
`address` обязателен для чтения; `namespace` по умолчанию пуст.
Без `kv` используется KV v2; допустимы только `1` и `2`.
Без `timeout` чтение ограничено `5s`. Перенаправления Vault запрещены.
`ca_file = "/path/to/vault-ca.pem"` добавляет публичные PEM-сертификаты к системным CA
для выбранного бэкенда. Поле работает и в `[vault.backends.<имя>]`; оно не наследуется
от `[vault]`. Без `ca_file` используются системные CA. Проверка имени сервера остаётся.

На Unix файл должен принадлежать текущему пользователю, быть обычным файлом, не симлинком,
и не давать группе/остальным никаких прав: например, `chmod 600` или `chmod 400`.
Лимит — 1 MiB. Путь литеральный; относительный путь считается от текущего каталога,
не от каталога конфига. Используйте абсолютный путь и только публичные сертификаты.
Недоступный, небезопасный или некорректный PEM даёт код `3`, без отката на системные CA.
На Windows явно указанному `ca_file` доверяем без проверки владельца и ACL.
Защитите файл от замены другими пользователями: подмена CA позволяет перехватить Vault-токен. `config show` и `auth status` файл CA не читают.

Токен Vault ищется по порядку: keyring (`rbw`, затем macOS keychain,
сервис `vault`, аккаунт `token`), `VAULT_TOKEN`, затем `vault.token`.
Все бэкенды используют эту общую цепочку, не `vault.backends.<имя>.token`.
Передайте токен через защищённое окружение или keyring; пример его не сохраняет.
Флага для токена Vault нет; разрешение ссылки не записывает токен в файл.
`VAULT_ADDR` и `VAULT_NAMESPACE` не читаются: адрес и пространство имён берутся
из выбранного бэкенда в конфиге.

`config show` не раскрывает ссылки. Поля учётных данных всегда дают `<masked>`,
даже если содержат ссылку; прочие поля показывают исходную ссылку с источником `file`.
`auth status` называет ссылку и проверяет только локальную доступность источника.
Для Vault статус `selected` означает настроенный бэкенд, а не доступность сервера
или действительность токена. Запросов к Vault эта команда не делает.
Диагностика скрывает разрешённые секреты и токен Vault.

| Ошибка ссылки | Код |
| --- | --- |
| Неверный синтаксис, неизвестный бэкенд, недоверенный источник | 3 |
| Пустая/незаданная переменная, недоступная запись keyring или токен Vault | 3 |
| Vault: HTTP 404, отсутствующее, пустое или неподходящее поле | 3 |
| Vault: таймаут, ошибка сети, HTTP 401/403, редирект, запечатанное хранилище, 5xx | 13 |

Неудачное разрешение ссылки останавливает операцию, без перехода к другому источнику.

Конфига нет — команда не спрашивает и файл не создаёт: падает с прежним
`error:no_conn|no config at <путь>` и строкой `hint: run jmdb config init to create it`.
`config init` требует терминал, отказывается перезаписывать существующий файл, а отмена
ничего не создаёт.

## Команды

```sh
jmdb tables                       # список таблиц
jmdb find order                   # где встречается имя: таблицы, вьюхи, колонки
jmdb schema users                 # users(id:INTEGER PK, …)
jmdb describe users               # счётчик, индексы, FK
jmdb q "SELECT * FROM users" -f json --limit 0
jmdb q --file report.sql          # "-" читает stdin
jmdb exec "INSERT INTO users (name) VALUES ('Alice')"
jmdb exec --file migrations/001.sql  # "-" читает stdin
jmdb exec-file migrations/001.sql
jmdb diff --from staging --to prod   # схемы двух коннектов
jmdb audit                        # пропавшие PK, индексы, фантомные FK
jmdb recipe list                  # встроенные и локальные SQL-рецепты
jmdb recipe run pg_strange_fk     # FK, у которых не совпадают типы
jmdb erd                          # связи таблиц текстом
```

Полный список: `jmdb --help`, он же быстрее любого документа. Коды выхода и форматы
(`csv`, `tsv`, `json`, `jsonl`) — в [`../skills/jmdb/SKILL.md`](../skills/jmdb/SKILL.md).

## Логи

`-v` (`--verbose`) включает info, `-vv` — debug, `-vvv` — trace.
Без флага печатаются только предупреждения и ошибки. Все события идут в stderr
как `jmdb: <уровень>: <сообщение>`; stdout и коды выхода не меняются.
Логи содержат метаданные операций, но не токены, пароли, тела ответов или SQL-текст.

## Для агента

Скилл лежит внутри пакета: `$out/share/jmdb/skills/jmdb/SKILL.md`. Как подключить его
к pi agent или zcode — [`../llms.txt`](../llms.txt).

## Разработка

```sh
make -C .. jmdb-test           # go test ./jmdb/...
make -C .. jmdb-integration    # docker compose: PostgreSQL и ClickHouse
```
