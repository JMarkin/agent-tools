# jmdb (Go)

CLI для баз данных, оптимизированный под AI-агентов: одна команда `snap` отдаёт схему, счётчики строк, профили колонок и связи. Один статический бинарь без cgo и без внешнего рантайма.

```
jmdb snap

users(id:INTEGER PK, name:TEXT, email:TEXT, role:TEXT) [4]
  name:TEXT distinct=4 values=[Alice=1,Bob=1,Charlie=1,Dana=1]
  role:TEXT distinct=3 values=[user=2,admin=1,moderator=1]
---
users -< orders.user_id
```

## Сборка

Нужен Go 1.26+.

```
make build            # bin/jmdb
go install ./cmd/jmdb
```

Бинарь собирается под Linux, macOS и Windows, `CGO_ENABLED=0`:

```
make cross            # linux/amd64, linux/arm64, darwin/amd64, darwin/arm64, windows/*
```

## Nix

Флейк даёт devShell, пакет и модули для Home Manager, NixOS и nix-darwin.

```
nix develop           # go, gopls, gofumpt, golangci-lint, nixd
nix build             # ./result/bin/jmdb
```

Подключение (flake-input `jmdb`):

```nix
# Home Manager — бинарь, env, декларативные подключения
programs.jmdb = {
  enable = true;
  settings.budget = 20000;         # JMDB_BUDGET
  settings.url = "postgresql://user@host:5432/shop";  # JMDB_URL, без пароля: значение попадает в nix store
  connections.shop.url = "postgresql://user@host:5432/shop";
  active = "shop";
};

# NixOS / nix-darwin — только бинарь и env
programs.jmdb.enable = true;
```

Скилл для агента лежит внутри пакета — `${programs.jmdb.package}/share/jmdb/skills`.
Свой `$HOME` модуль не трогает: путь добавляется в конфиг агента
(pi: `settings.json.skills`, см. `home/programs/ai/pi/default.nix` в dotfiles).

`programs.jmdb.connections` пишет `~/.jmdb/connections.json` ссылкой в store, поэтому
`jmdb connect`/`use` в это время падают с `read-only file system`. Локальный `./.jmdb`
в каталоге проекта перекрывает `~/.jmdb`, так что для сохранения подключений из CLI
уберите опцию `connections` (или работайте в проекте).

Часть шаблона Spec Kit (`.specify/`, `.agents/skills/`, `AGENTS.md`) приехала из
`nix-templates`: правила проекта — в `.specify/memory/constitution.md`.

## Автодополнение

Пакет из флейка сам ставит дополнения для bash, zsh и fish: nix линкует
`share/bash-completion/completions`, `share/zsh/site-functions` и
`share/fish/vendor_completions.d` в окружение.

Без nix подключите вручную в текущей сессии:

```
source <(jmdb completion bash)   # bash
source <(jmdb completion zsh)    # zsh
```

Подсказываются алиасы `use`, имена таблиц (`schema`, `describe`, `indexes`, `fks`,
`sample`, `count`, `profile`) и форматы `--format` у `q`/`query`.

## Поддерживаемые БД

| База       | URL                                                                   |
| ---------- | --------------------------------------------------------------------- |
| SQLite     | `data.db`, `./shop.db`, `sqlite:///abs/path/shop.db`, `C:\data\x.db`  |
| PostgreSQL | `postgresql://user:pass@host:5432/db` или `postgres://...`            |
| ClickHouse | `clickhouse://user:pass@host:9000/db?secure=true`                     |

ClickHouse: Go-драйвер говорит по нативному протоколу, поэтому порт — `9000` (TLS — `9440`), а не HTTP `8123`. На `8123` команда вернёт явную ошибку с подсказкой про нативный порт.

MySQL/MariaDB, DuckDB, SQL Server и MongoDB в этой сборке не поддерживаются.

## Быстрый старт

```
jmdb connect shop.db
jmdb snap
jmdb q "SELECT * FROM users WHERE role = 'admin'"
jmdb q "SELECT * FROM users" -f json --limit 0
jmdb exec "INSERT INTO users (name) VALUES ('Alice')"
jmdb exec-file migrations/001.sql
jmdb q --file report.sql
cat huge.sql | jmdb q --file -

jmdb connect "postgresql://user:pass@localhost:5432/shop" --as pg
jmdb use pg
jmdb status
```

Без `connect` URL можно передать через окружение:

```
export JMDB_URL="postgresql://user:pass@host/db"
jmdb snap
```

`q`, `query` и `explain` читают SQL ещё и из файла: `--file <path>`. Значение `-` читает
stdin. `--file` не совмещается с SQL-аргументом, а непустой файл с несколькими запросами
выполняется по порядку; для такого файла `-f json` — ошибка, берите `-f jsonl`.
`exec-file` по-прежнему выполняет SQL-файл и печатает суммарный `affected:N`.

Коннекты хранятся в `.jmdb/connections.json`: сначала в текущем каталоге, иначе в `~/.jmdb`, иначе создаётся локальный.

## Команды

| Команда                        | Вывод                    | Описание                          |
| ------------------------------ | ------------------------ | --------------------------------- |
| `connect <url> [--as name]`    | `connected:name`         | Подключиться и сохранить          |
| `use <name>`                   | `active:name`            | Переключить коннект               |
| `status`                       | `name\|driver\|url`      | Активный коннект                  |
| `tables`                       | по строке на таблицу     | Список таблиц                     |
| `schema [table]`               | `users(id:INTEGER PK, …)`| Компактная схема                  |
| `describe <table>`             | строки                   | Счётчик, индексы, FK              |
| `indexes <table>`              | `idx_email(UNIQUE email)`| Индексы                           |
| `fks <table>`                  | `user_id->users.id`      | Внешние ключи                     |
| `q <sql> [-f fmt] [--pretty]`  | csv/tsv/json/jsonl       | Запрос, по умолчанию лимит 20    |
| `q --file <path>`              | csv/tsv/json/jsonl       | SQL из файла, `-` — stdin         |
| `sample <table> [N]`           | как `q`                  | Случайные строки, по умолчанию 5  |
| `count <table> [where]`        | `42`                     | Число строк                       |
| `exec <sql>`                   | `affected:3`             | Изменение данных                  |
| `exec-file <path>`             | `affected:47`            | Выполнить SQL-файл                |
| `explain <sql> [--file <path>]` | строки плана           | План запроса                      |
| `profile <table>`              | профиль колонок          | distinct, nulls, min/max, значения|
| `snap`                         | схема + профили + ERD    | Весь контекст БД за один вызов    |
| `audit [--connections N]`      | `no_pk:table`            | Проблемы структуры                |
| `erd`                          | `users -< orders.user_id`| Карта связей                      |
| `diff --from a --to b`         | `+`/`-`/`~`              | Сравнение схем двух коннектов     |

`--limit 0` означает «без лимита».

`audit --connections N` — целое от 1 до 32, по умолчанию `4`. Ограничивает число
параллельных проверок таблиц и размер пула соединений, только для этого вызова:
соединения не резервируются, настройки других команд не меняются. Неверное значение —
ошибка usage до подключения к БД. SQLite всегда работает через одно соединение и
проверяет таблицы по очереди. На загруженном сервере ставьте `1`.

Обрезка видна в stderr, stdout всегда чистые данные:

```
note:rows 20+ (limit)          # есть ещё строки, подними --limit или сузь WHERE
note:rows 12/20 (budget)       # упёрлись в JMDB_BUDGET
```

`JMDB_BUDGET` — бюджет ответа в байтах (по умолчанию `-1`, без ограничений). Режет целыми строками, JSON остаётся валидным. NULL в csv/tsv — это `\N`, пустая строка — пустая ячейка; полночь в timestamp печатается как `2024-01-02`. `--pretty` включает отступ у `-f json|jsonl`.

## Экономия токенов против dbcli

Замер: одинаковый SQLite-файл (200 `users`, 1000 `orders`), одинаковые команды, токены — `tiktoken`, `cl100k_base`, по сумме stdout+stderr.

| Команда                     | dbcli      | jmdb     | Δ      |
| --------------------------- | ---------- | -------- | ------ |
| `snap`                      | 355 t      | 355 t    | 0%     |
| `profile users`             | 202 t      | 202 t    | 0%     |
| `erd`                       | 40 t       | 40 t     | 0%     |
| `q` (по умолчанию)          | 2312 t     | 490 t    | −79%   |
| `q` (по 20 строк в обоих)   | 354 t      | 363 t    | +3%    |
| `q -f json` (по 20 строк)   | 407 t      | 297 t    | −27%   |

Откуда что берётся:

- `q` по умолчанию — главный выигрыш: лимит 20 строк вместо 100. На широкой таблице это −79%.
- `q -f json` — компактные сепараторы (`{"a":1}` вместо `{"a": 1}`): −27%.
- На равном числе строк формат почти нейтрален: +3% — это строка `note:rows 20+ (limit)` в stderr, плата за то, что агент видит обрезку и не досчитывает по неполным данным.
- `snap`, `profile`, `erd` совпадают с оригиналом символ в символ.

## Коды возврата

`0` ok, `1` sql_error, `2` conn_error, `3` no_conn, `4` not_found, `5` usage. Ошибки идут в stderr строкой `error:<type>|<message>`, stdout остаётся чистым для пайпов.

Коды `4` и `5` действительно возвращаются, а вызов без аргументов печатает help и выходит с `5`.

## Интеграционные тесты

`docker compose` поднимает три движка с одинаковым сидом (`users`, `orders`, FK, индексы): PostgreSQL, ClickHouse и SQLite-файл.

```
make up                # docker compose up -d --wait
make test-integration  # прогон с JMDB_TEST_PG_URL / JMDB_TEST_CH_URL / JMDB_TEST_SQLITE_PATH
make down              # остановить и удалить тома
```

Юнит-тесты идут без Docker: `make test`. Полная проверка: `make check` (lint + тесты + кросс-сборка).

Тесты Postgres и ClickHouse сами пропускаются, если переменные `JMDB_TEST_*` не заданы.

## Для агентов

```
Database access: use `jmdb` CLI.
- `jmdb snap` for full DB context
- `jmdb q "SQL"` to query (default limit 20)
- `jmdb exec "SQL"` to write
```

## Идея

Набор команд и формат вывода выросли из идеи [JustVugg/dbcli](https://github.com/JustVugg/dbcli).
