# jconf

CLI-обёртка над REST API Confluence для AI-агента: одна команда — один результат,
дешёвый по токенам stdout, машинная структура по флагу, стабильные коды выхода.
Один статический бинарь, `CGO_ENABLED=0`.

Только **Confluence Server и Data Center**: авторизация — personal access token в
заголовке `Authorization: Bearer …`. Cloud не поддерживается (там другой вид
идентификаторов вложений).

## Установка и запуск

```sh
go build ./cmd/jconf      # ./jconf, единственный поддерживаемый путь сборки (см. «Известные ограничения»)
nix develop               # go, gopls, golangci-lint, govulncheck, nixd
make check                # gofmt, vet, golangci-lint, тесты, кросс-сборка
```

## Конфиг

Порядок поиска, первый найденный файл выигрывает:

1. `--config <путь>`;
2. `$JCONF_CONFIG`;
3. `./.jconf/config.toml` в текущем каталоге;
4. `$XDG_CONFIG_HOME/jconf/config.toml`;
5. `~/.config/jconf/config.toml`.

Явный путь (`--config`, `JCONF_CONFIG`) не проваливается дальше: нет файла — ошибка,
без вопросов и без создания файла. Вверх по каталогам CLI не ищет.

```toml
default = "prod"

[targets.prod]
url = "https://confluence.internal"   # без суффикса /rest/api
timeout = "30s"                       # на запрос, по умолчанию 30s
max_download = "52428800"             # байт на вложение, по умолчанию 50 MiB
```

Первый запуск без конфига и с терминалом спрашивает URL, токен (ввод не виден) и имя
таргета, затем пишет `./.jconf/config.toml` (каталог `0700`, файл `0600`) и продолжает
команду. Рядом создается `.jconf/.gitignore` с `config.toml*`. Без терминала (CI, агент)
CLI сразу падает с кодом 3 и подсказкой про `JCONF_CONFIG`.

Существующий конфиг не правится никогда. Токен из окружения — `JCONF_<TARGET>_TOKEN` —
перекрывает `token` в файле, но к конфигу, найденному в текущем каталоге, не применяется:
чужой репозиторий мог бы увести секрет на свой URL. Чтобы разрешить, назовите файл явно
через `--config` или `JCONF_CONFIG`. Токен, набранный руками, пишется в файл, только если
этот путь покрыт git ignore (или каталог вне git).

`<TARGET>` — имя в верхнем регистре, `-` и `.` заменены на `_`: таргет `prod-eu`
читает `JCONF_PROD_EU_TOKEN`. Плейсхолдеры — в `.env.example`.

Переменные: `JCONF_CONFIG` (путь к файлу), `JCONF_<TARGET>_TOKEN` (секрет).

## Команды

Пять групп; `<ref>` — числовой id, URL страницы (`/pages/<id>/<Title>`,
`viewpage.action?pageId=<id>`, `/x/<token>`) или пара `--space K --title T`.

| группа | что делает |
|---|---|
| `page` | чтение и правка страниц: `get`, `children`, `tree`, `history`, `diff`, `create`, `update`, `delete`, `move`, `copy`, `restrictions get/set` |
| `comment` | комментарии: `list`, `add` (обычный, ответ по `--reply-to`, inline по `--inline --text`) |
| `attachment` | файлы страницы: `list`, `download`, `images`, `upload`, `delete` |
| `label` | метки: `list`, `add` |
| `search` | поиск по CQL (`--cql`) или обычными словами |

```sh
jconf page get --space DEV --title Runbook -o runbook.md
jconf page update 123456789 --section "Deploy" --body-file deploy.md
jconf comment list 123456789 --all
jconf attachment download 123456789 --all -o ./files
jconf label add 123456789 ops
jconf search 'space = DEV and label = ops' --cql
```

### Глобальные флаги

| флаг | по умолчанию | смысл |
|---|---|---|
| `-f`, `--format` | `text` | `text`, `json`, `jsonl` |
| `--max-bytes` | `20000` | лимит байт на stdout; `0` снимает |
| `--config` | `./.jconf/config.toml`, затем XDG | файл конфига; перекрывает `JCONF_CONFIG` |
| `--target` | `default` из файла | к какому инстансу идти |
| `--timeout` | `timeout` таргета | таймаут запроса |

Общие флаги тел и ссылок: `--body-format markdown|storage`, `--body`/`--body-file`
(`-` — stdin), `--limit N`/`--all`, `--dry-run`, `--force`.

### Вывод

`text` — одна строка на элемент, дешёвый по токенам. `json`/`jsonl` — та же
структура. Ошибки всегда одна строка в stderr: `jconf: <сообщение>` и, если
есть, `(hint: …)`. В stdout при ошибке ничего не пишется.

`page get` печатает метаданные, тело — усечённое по `--max-bytes` или целиком в
`-o FILE`. Заметки в stderr (код выхода при них 0): `truncated: kept <n> bytes`,
`conversion dropped <n> elements`, `more results exist: rerun with --limit`,
`wrote <n> bytes to <path>`.

### Пагинация

`--limit N` — размер батча на запрос, по умолчанию 25. `--all` идёт по `next`
ссылкам до жёсткого предела 1000 элементов; упор в предел печатает
`more results exist: rerun with --limit` в stderr и всё равно отдаёт код 0.

### Markdown

Тела конвертируются библиотекой в обе стороны: storage XHTML → Markdown при
чтении, Markdown → storage при записи. Макросы, layout'ы и task-метаданные в
Markdown не выражаются и не переживают round-trip; при чтении инструмент
сообщает об этом (`conversion dropped <n> elements`). Обход — `--body-format
storage`: читать и писать сырой XHTML.

## Коды выхода

Коды только дописываются в конец, не перенумеровываются.

| код | значение | пример |
|---|---|---|
| 0 | ok | успех, `--dry-run`, пустой список, упор в предел пагинации |
| 1 | failure | неклассифицированная ошибка |
| 2 | usage | плохой флаг или аргумент, неразобранный `<ref>`, неизвестный target, нет `--force` |
| 3 | config | нет/битый конфиг, URL не http(s), у target нет токена |
| 4 | not found | 404 страницы/вложения/комментария, title lookup без результатов |
| 5 | upstream | 400, 409 на create, 429, 5xx, сеть, таймаут, не-JSON ответ, превышен лимит ответа |
| 6 | busy | lock занят (пока не используется) |
| 7 | auth | 401, 403 |
| 8 | conflict | 409 на update, несовпадение `--version` |

Полный контракт команд, флагов и форм вывода — `specs/jconf-confluence-cli/contracts/cli.md`.

## Скилл для агента

`skills/jconf/SKILL.md` — компактное описание всей поверхности для агента.
Nix-пакет должен класть его в `$out/share/jconf/skills`; путь добавь в конфиг
своего агента (pi: `settings.json.skills`).

## Раскладка

```
cmd/jconf/            тонкий main: os.Exit(cli.Execute())
internal/cli/         cobra-команды, глобальные флаги, completion, exit code
internal/confluence/  REST-клиент Server/DC: страницы, комментарии, вложения, метки, поиск
internal/content/md/  storage XHTML ↔ Markdown (golden-тесты на фикстурах)
internal/config/      TOML + env-override, выбор target
internal/pageref/     разбор ссылок на страницу
internal/output/      text|json|jsonl, --max-bytes
internal/errs/        типизированная ошибка → код, одна строка в stderr
internal/state/       XDG-каталог и lock-файл (пока не используются CLI)
internal/cache/       SQLite-кеш (пока не используется CLI)
nix/                  package.nix + модули Home Manager, NixOS, nix-darwin
skills/jconf/         SKILL.md
tests/                сюда интеграционные тесты (*_test.go, *.http)
```

## Разработка

```sh
make check     # gofmt, vet, golangci-lint, go test ./... -count=1, кросс-сборка
make test
make lint
make cross
```

Новая команда: `newXCmd()` в `internal/cli/<группа>.go`, `Args: usageArgs(...)`,
ошибки через `errs.New(code, ...)`, результат через `emit(cmd, output.Payload{…})`,
тест на `ExecuteArgs(args, &stdout, &stderr)`.

## Известные ограничения

- **Nix-упаковка устарела** (D15). `flake.nix` и `nix/package.nix` всё ещё
  описывают пакет `mycli` и ставят `skills/mycli/SKILL.md`, которого нет:
  `nix build` падает. Linux/darwin-сборки из `make cross` работают, CI/CD через
  nix — нет. Починка — отдельная задача.
- `internal/cache` и `internal/state` остались от каркаса: CLI их не вызывает,
  `JCONF_STATE_DIR` ни на что не влияет.
- `page tree` знает только корневой ancestor, поэтому `depth` равен 0 или 1.
- Lock-файл держит только пишущая команда; читающие не берут lock и не создают
  кеш.
