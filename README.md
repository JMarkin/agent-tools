# agent-tools

CLI-инструменты для LLM-агентов: один Go-модуль, один flake, одна dev-shell.

| тул                | что делает                                                | домен       |
| ------------------ | --------------------------------------------------------- | ----------- |
| [`jmdb`](jmdb)     | схема, запросы, запись для PostgreSQL, ClickHouse, SQLite | базы данных |
| [`jget`](jget)     | URL → чистый markdown: кэш, гарды, браузерный движок      | веб         |
| [`jmmail`](jmmail) | почта только на чтение: EWS + IMAP, локальный кэш         | почта       |
| [`jconf`](jconf)   | страницы, комментарии, вложения, CQL Confluence           | Confluence  |

Общий контракт: stdout — только payload, диагностика в stderr, коды выхода из
документированного набора.

Агенту: [`llms.txt`](llms.txt) — установка, подключение скилла, контракт вывода,
переменные окружения. Человеку — дальше по файлу.

## Установка

### Nix

```nix
inputs.agent-tools.url = "git+https://git.jmarkin.ru/jmarkin/agent-tools";
```

```nix
home.packages = [ inputs.agent-tools.packages.${pkgs.system}.jmdb ];

# или модуль: бинарь, env и shell-комплишены; файлы конфига модуль не пишет
programs.jmdb.enable = true;
```

Пакеты: `agent-tools.packages.<system>.{jmdb,jget,jmmail,jconf}` — бинарь, shell-комплишены
и скилл в `$out/share/<тул>/skills/<тул>`. Без flake:

```sh
nix profile install github:JMarkin/agent-tools#jmdb
```

### Бинарный кэш

Сборки по тегам выгружаются в Cachix, поэтому `nix build` берёт готовые пути вместо
компиляции:

```sh
cachix use jmarkin-agent-tools
```

Без `cachix` — в `~/.config/nix/nix.conf` (или `nix.settings` в NixOS):

```ini
extra-substituters = https://jmarkin-agent-tools.cachix.org
extra-trusted-public-keys = jmarkin-agent-tools.cachix.org-1:8b3YSXkdglGAYBpp6WUj42WOEl3YjMxQ8TU/lMoCJAE=
```

Флейк объявляет кэш в `nixConfig`: `nix build github:JMarkin/agent-tools#jmdb` один раз
спросит, доверять ли подстановке. Если флейк подключён как input чужого флейка, его
`nixConfig` не применяется — нужен один из способов выше.

Кэш наполняется только по тегам. В `nix-cache` джобе версия не подменяется тегом,
поэтому пути совпадают с `nix build` на том же коммите.

### Готовые бинари

Тег в [зеркале на GitHub](https://github.com/JMarkin/agent-tools/releases) собирает релиз:
Linux (amd64, arm64), macOS (amd64, arm64), Windows (amd64) — 20 архивов плюс
`checksums-sha256.txt`. Имя: `<тул>-<тег>-<os>-<arch>.tar.gz` (Windows — `.zip`).

| тул      | один пакет (пример)                                                                      |
| -------- | ---------------------------------------------------------------------------------------- |
| `jmdb`   | `gh release download --repo JMarkin/agent-tools --pattern 'jmdb-*-linux-amd64.tar.gz'`   |
| `jget`   | `gh release download --repo JMarkin/agent-tools --pattern 'jget-*-darwin-arm64.tar.gz'`  |
| `jmmail` | `gh release download --repo JMarkin/agent-tools --pattern 'jmmail-*-linux-arm64.tar.gz'` |
| `jconf`  | `gh release download --repo JMarkin/agent-tools --pattern 'jconf-*-windows-amd64.zip'`   |

В архиве `<тул>/bin/<тул>` и `<тул>/share/<тул>/skills/<тул>/SKILL.md`.
`release not found` — тегов ещё нет, ставь через Nix. Версия в бинаре совпадает с тегом
символ в символ; `dev` или `unstable` в релизе — баг.

### Скилл агента

Скилл лежит внутри пакета и архива. Как отдать его своему агенту (pi agent, zcode,
что угодно ещё) — раздел «Wire the skill into an agent» в [`llms.txt`](llms.txt).

## Разработка

```bash
nix develop           # go, golangci-lint, gofumpt, yara-x, smolvm
make build            # все бинари в bin/
make test             # go test ./... (живые тесты пропускаются)
make lint             # gofmt, go vet, golangci-lint
make jmdb-integration # docker compose для jmdb, живой контур для jget
```

`jget` собирается с cgo (движок yara-x), поэтому хостовые сборки — только из `nix develop`.
Остальные тулы собираются с `CGO_ENABLED=0`. Правила репозитория — `AGENTS.md`.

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

После изменения зависимостей обнови `vendorHash` в `flake.nix`:
`nix build .#jmdb 2>&1 | grep 'got:'`.

## Лицензия

MIT, см. `jmdb/LICENSE`.
