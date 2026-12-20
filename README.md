# agent-tools

CLI-инструменты для LLM-агентов: один Go-модуль, один flake, одна dev-shell.
Общий контракт: stdout — только payload, диагностика в stderr, коды выхода из
документированного набора.

| тул                              | что делает                                                | домен       |
| -------------------------------- | --------------------------------------------------------- | ----------- |
| [`jmdb`](jmdb/README.md)         | схема, запросы, запись для PostgreSQL, ClickHouse, SQLite | базы данных |
| [`jget`](jget/README.md)         | URL → чистый markdown: кэш, гарды, браузерный движок      | веб         |
| [`jmmail`](jmmail/README.md)     | почта только на чтение: EWS + IMAP, локальный кэш         | почта       |
| [`jconf`](jconf/README.md)       | страницы, комментарии, вложения, CQL Confluence           | Confluence  |

Конфиг, примеры команд и строки подключения живут в README самого тула.

## Установка

```sh
nix profile install github:JMarkin/agent-tools#jmdb
```

```nix
# модуль: бинарь, env и shell-комплишены; файлы конфига модуль не пишет
programs.jmdb.enable = true;
```

Дальше — [`llms.txt`](llms.txt): установка из приватного источника, бинарный кэш cachix,
готовые бинари из [releases](https://github.com/JMarkin/agent-tools/releases), проверка
версии, подключение скилла к агенту, переменные окружения и контракт вывода.

## Обновление

Для установки из GitHub Releases запустите `jmdb upgrade`, `jget upgrade`,
`jmmail upgrade` или `jconf upgrade`. Команда обновляет только запущенный
инструмент по его реальному пути. Она сверяет SHA-256 архива и обновляет
`share/<tool>/skills/<tool>/SKILL.md`, если он установлен рядом с `bin/`.
На Windows для `jget` также обновляется DLL. Нужны права записи в каталог установки.

В терминале инструменты раз в сутки проверяют общий релиз в фоне.
Уведомление появится в stderr при следующем запуске. Автоустановки нет.
Для Nix-сборок команда и проверка отключены. Обновляйте их через Nix.

## Разработка

```bash
nix develop           # go, golangci-lint, gofumpt, yara-x, smolvm
make build            # все бинари в bin/
make test             # go test ./... (живые тесты пропускаются)
make lint             # gofmt, go vet, golangci-lint
make integration      # живой контур: docker compose для jmdb, сети для jget
```

`jget` собирается с cgo, остальные тулы — с `CGO_ENABLED=0`, поэтому хостовые сборки —
только из `nix develop`. Правила репозитория — [`AGENTS.md`](AGENTS.md).

## Структура

```
lib/                 общий код: errs, cobrahelp
<тул>/cmd/<тул>      точка входа бинаря
<тул>/internal/      код тула, чужие тулы его не импортируют
<тул>/Makefile       сборка и тесты конкретного тула
nix/package.nix      один рецепт сборки для всех тулов
skills/<тул>/        инструкция для агента
wiki/<тул>/          база знаний по тулу
specs/               спеки новых фич
.github/workflows/   сборка релиза по тегу
```

## Лицензия

MIT, см. `jmdb/LICENSE`.
