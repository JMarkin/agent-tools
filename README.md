# agent-tools

CLI-инструменты для LLM-агентов: один Go-модуль, один flake, одна dev-shell.

Скачать: [Releases](https://github.com/JMarkin/agent-tools/releases) — Linux (amd64, arm64),
macOS (amd64, arm64), Windows (amd64).

| тул | один пакет (пример) |
| --- | --- |
| `jmdb` | `gh release download --repo JMarkin/agent-tools --pattern 'jmdb-*-linux-amd64.tar.gz'` |
| `jget` | `gh release download --repo JMarkin/agent-tools --pattern 'jget-*-darwin-arm64.tar.gz'` |
| `jmmail` | `gh release download --repo JMarkin/agent-tools --pattern 'jmmail-*-linux-arm64.tar.gz'` |
| `jconf` | `gh release download --repo JMarkin/agent-tools --pattern 'jconf-*-windows-amd64.zip'` |

| тул | что делает | домен |
| --- | --- | --- |
| [`jmdb`](jmdb) | схема, запросы, запись для PostgreSQL, ClickHouse, SQLite | базы данных |
| [`jget`](jget) | URL → чистый markdown: кэш, гарды, браузерный движок | веб |
| [`jmmail`](jmmail) | почта только на чтение: EWS + IMAP, локальный кэш | почта |
| [`jconf`](jconf) | страницы, комментарии, вложения, CQL Confluence | Confluence |

Общий контракт: stdout — только payload, диагностика в stderr, коды выхода из
документированного набора, у каждого тула свой `SKILL.md` для агента в `skills/<тул>/`.

## Установка

```nix
inputs.agent-tools.url = "git+https://git.jmarkin.ru/jmarkin/agent-tools";

# Home Manager
imports = [
  inputs.agent-tools.homeManagerModules.jmdb
  inputs.agent-tools.homeManagerModules.jget
  inputs.agent-tools.homeManagerModules.jmmail
];
programs.jmdb.enable = true;
```

Пакеты: `agent-tools.packages.<system>.{jmdb,jget,jmmail,jconf}`.
Каждый ставит бинарь, shell-комплишены и свой скилл в `$out/share/<тул>/skills/<тул>`.

### Готовые бинари

Тег в [зеркале на GitHub](https://github.com/JMarkin/agent-tools/releases) собирает релиз:
Linux (amd64, arm64), macOS (amd64, arm64), Windows (amd64) — по архиву на тул,
плюс `checksums-sha256.txt`.

Имя архива: `<тул>-<тег>-<os>-<arch>.tar.gz` (Windows — `.zip`), тег внутри имени.
Скачать один пакет по шаблону:

```bash
gh release download --repo JMarkin/agent-tools --pattern 'jmdb-*-linux-amd64.tar.gz'
tar xzf jmdb-*-linux-amd64.tar.gz
./jmdb/bin/jmdb --version
gh release download --repo JMarkin/agent-tools --pattern 'checksums-sha256.txt'
sha256sum -c checksums-sha256.txt --ignore-missing
```

На macOS бинарь не подписан: `xattr -d com.apple.quarantine jget/bin/jget`.
На Windows `jget` лежит рядом с `yara_x_capi.dll` — распаковывай архив целиком.
Версия в бинаре совпадает с тегом символ в символ; `dev` или `unstable` в релизе — баг.

## Разработка

```bash
nix develop           # go, golangci-lint, gofumpt, yara-x, smolvm
make build            # все бинари в bin/
make test             # go test ./... (живые тесты пропускаются)
make lint             # gofmt, go vet, golangci-lint
make jmdb-test        # любой таргет пробрасывается в <тул>/Makefile
make jmdb-integration # docker compose для jmdb, живой контур для jget
nix build .#jmdb
```

`jget` собирается с cgo (движок yara-x), поэтому хостовые сборки — только из `nix develop`.
Остальные тулы собираются с `CGO_ENABLED=0`.

## Структура

```
lib/                 общий код: errs, cobrahelp
<тул>/cmd/<тул>      точка входа бинаря
<тул>/internal/      код тула, чужие тулы его не импортируют
<тул>/Makefile       сборка и тесты конкретного тула
nix/package.nix      один рецепт сборки для всех тулов
nix/home-manager/, nix/system/
skills/<тул>/        инструкция для агента
wiki/<тул>/          база знаний по тулу
specs/               спеки новых фич
```

После изменения зависимостей обнови `vendorHash` в `flake.nix`:
`nix build .#jmdb 2>&1 | grep 'got:'`.

## Лицензия

MIT, см. `jmdb/LICENSE`.
