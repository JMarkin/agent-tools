# jget

URL → чистый markdown для LLM-агента: один бинарник, без сервера, без телеметрии.
Браузер нужен только последней ступени.

```sh
jget fetch https://example.com/docs
```

stdout — только payload. Диагностика и предупреждения уходят в stderr строкой
`jget: <level>: <message>`. Код выхода говорит, что случилось.

## Установка

```sh
nix profile install github:JMarkin/agent-tools#jget   # движок yara-x уже внутри
gh release download --repo JMarkin/agent-tools --pattern 'jget-*-linux-amd64.tar.gz'
```

Сборка мимо nix требует cgo, `pkg-config` и `libyara_x_capi`: гард подписей использует
YARA-X, при `CGO_ENABLED=0` его место занимает слабее работающий regexp-набор.

Ступень рендера идёт через microVM, ей нужна аппаратная виртуализация: `/dev/kvm` на
Linux, Hypervisor.framework на macOS arm64. Без неё `fetch` работает на обычных
страницах, а `browser` — нет. macOS-бинарь не подписан: `xattr -d com.apple.quarantine`.
На Windows рядом с `jget.exe` лежит `yara_x_capi.dll` — распаковывай архив целиком.

## Команды

```sh
jget fetch https://example.com/docs              # одна страница в markdown
jget fetch --format json https://example.com     # md, json или jsonl
jget fetch --max-stale 1h https://example.com    # из кэша, если свежее часа
jget context url1 url2 url3                      # несколько страниц одним документом
jget submit https://api.example.com --method POST --data '{"q":"x"}'
jget login https://site/login --session work     # форма входа, cookies в сессию
jget otp work                                    # TOTP из JGET_OTP_WORK_SECRET
jget cache stats                                 # архив: размер и записи
jget doctor                                      # что готово, что нет
```

Полный список: `jget --help`. Форматы, флаги и коды выхода —
[`../skills/jget/SKILL.md`](../skills/jget/SKILL.md).

## Репозитории

Ссылка на файл, каталог или корень репозитория читается из репозитория, а не из
отрисованной страницы: файл — байт в байт с языком в ограде, каталог — таблица
записей с типом и размером, корень — описание, ветвь по умолчанию, листинг и README.
Ссылка без ревизии берёт ветвь по умолчанию с самого хоста, а не угаданный `main`.

Хосты объявляются списком, одна запись на развёртывание. `kind` — `github`,
`gitlab`, `forgejo` или `gitea`; `url` — чистый `https://host[:port]` без пути и
query. Токен в файл не пишется: он приходит из `JGET_<NAME>_TOKEN` (по полю
`name`), иначе из `JGET_<KIND>_TOKEN`, затем из переменной вендора, потом из
проектного и пользовательского файлов.

```toml
[[code_hosts]]
kind = "github"
url  = "https://github.com"

[[code_hosts]]
kind = "gitlab"
url  = "https://gitlab.example.com"
name = "corp"        # токен: JGET_CORP_TOKEN

[[code_hosts]]
kind = "forgejo"
url  = "https://code.example.com"
name = "home"

[[code_hosts]]
kind = "gitea"
url  = "https://gitea.example.org"
name = "work"
```

Старая секция `[github]` (`token`, `host`) работает как одна запись `github`;
`JGET_GITHUB_TOKEN`, `GITHUB_TOKEN` и `JGET_GITHUB_HOST` сохранили прежний смысл.

Отказ различается по коду выхода: 4 — нет репозитория, ref или пути (или он не
виден этому токену), 5 — токен отклонён, 6 — квота исчерпана (в сообщении время
сброса), 8 — сеть. Отказ не попадает в архив. 404 на приватный репозиторий —
не ошибка доступа: так хост не даёт прощупывать приватные репозитории.

Объявленный хост доступен и на приватном адресе: объявление — это разрешение.
Необъявленный приватный адрес по-прежнему отказывает.

## Конфиг

`~/.config/jget/settings.toml` или путь в `JGET_CONFIG`; флаги перекрывают файл,
файл перекрывает дефолты.

```toml
archive_dir = "~/.cache/jget"
max_tokens = 8000
max_stale = "1h"
timeout = "30s"
guard_action = "block"    # что делать при срабатывании гарда
engine_idle = "1h"        # 0 — держать машину рендера всегда
```

Переменные окружения повторяют ключи: `JGET_VERBOSE`, `JGET_MAX_STALE`,
`JGET_STATE_DIR`, `JGET_SSRF_ALLOWLIST`. Секреты — только из окружения:
`JGET_OTP_<NAME>_SECRET`, `JGET_<NAME>_TOKEN`.

Файл правится командами:

```sh
jget config                        # он же config show: путь и значения с источником
jget config path                   # только путь, ничего не создаёт
jget config set max_stale="2h"
jget config unset engine_idle
jget config edit                   # $VISUAL/$EDITOR; комментарии и порядок остаются
jget config show --global          # пользовательский файл, --local — ./.jget/settings.toml
jget auth status                   # источники токенов и логинов, без значений
```

`config show` печатает `path = <путь>`, дальше `key = value # file|default|env|flag`;
токен — `<masked>`. Файла нет — вывод строится на дефолтах, код 0. `--global` и `--local`
вместе — ошибка использования. `config init` у jget нет: обязательных полей у него тоже
нет. `config set` пересобирает файл, поэтому комментарии и порядок теряются; для правки
руками есть `config edit`.

`auth status` перечисляет источники каждого токена и логина со статусом (`selected`,
`unavailable`, `locked`, `not applicable (untrusted config)`, `not tried`) и никогда не
печатает значение. Токены jget берёт из окружения и файла; keyring он не читает, строки
`rbw` и `security` в отчёте только называют место, где токен мог бы лежать. Заблокированное
хранилище инструмент не разблокирует.

Гарды: SSRF на dial и после каждого редиректа, две проверки на prompt-injection —
эвристика по скрытой разметке и сигнатуры YARA-X. Подробности и замеры — `../wiki/jget/`.

## Для агента

Скилл лежит внутри пакета: `$out/share/jget/skills/jget/SKILL.md`. Как подключить его
к pi agent или zcode — [`../llms.txt`](../llms.txt).
