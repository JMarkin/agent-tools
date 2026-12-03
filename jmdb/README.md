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
