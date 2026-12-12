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

## Для агента

Скилл лежит внутри пакета: `$out/share/jmdb/skills/jmdb/SKILL.md`. Как подключить его
к pi agent или zcode — [`../llms.txt`](../llms.txt).

## Разработка

```sh
make -C .. jmdb-test           # go test ./jmdb/...
make -C .. jmdb-integration    # docker compose: PostgreSQL и ClickHouse
```
