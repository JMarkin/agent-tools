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

Модуль: `programs.jget.enable = true;` — только home-manager, системного модуля нет:
движку рендера нужны `/dev/kvm` и права пользователя. Остальные платформы и архивы —
[releases](https://github.com/JMarkin/agent-tools/releases).

Сборка мимо nix требует cgo, `pkg-config` и `libyara_x_capi`: гард подписей использует
YARA-X, при `CGO_ENABLED=0` его место занимает слабее работающий regexp-набор.

Ступень рендера идёт через microVM, ей нужна аппаратная виртуализация: `/dev/kvm` на
Linux, Hypervisor.framework на macOS arm64. Без неё `fetch` работает на обычных
страницах, а `browser` — нет. macOS-бинарь не подписан: `xattr -d com.apple.quarantine`.
На Windows рядом с `jget.exe` лежит `yara_x_capi.dll` — распаковывай архив целиком.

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
archive_dir = "~/.local/share/jget/archive"
max_tokens = 8000
max_stale = "1h"
timeout = "30s"
guard_action = "block"    # что делать при срабатывании гарда
engine_idle = "1h"        # 0 — держать машину рендера всегда
```

Переменные окружения повторяют ключи: `JGET_VERBOSE`, `JGET_MAX_STALE`,
`JGET_STATE_DIR`, `JGET_SSRF_ALLOWLIST`. Секреты — только из окружения:
`JGET_OTP_<NAME>_SECRET`, `JGET_<NAME>_TOKEN`.

### Ссылки на секреты

Поля `code_hosts[].token` и `instances[].token` принимают ссылки.
Обычные переменные токенов сохраняют приоритет перед `code_hosts[].token` и совместимым
`github.token`. Для каждого допустимого объявления того же origin порядок — named, kind,
vendor; доверие, неоднозначность kind и порядок duplicate peers остаются прежними.
Перекрытый токен не разбирается, даже если содержит ошибочную ссылку. `auth status`
показывает фактически выбранную переменную без раскрытия значения. Если env не победил,
проверяем только выбранный файловый токен; ошибка его ссылки не включает fallback.
Обычные литералы не запускают автоматический keyring lookup.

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

Для jget дополнительно действуют проверки владельца и прав файла.

`--print-config` и конфигурация в `doctor` маскируют default/named Vault-токены, не меняя
исходный конфиг. `config show` сохраняет метаданные записанной ссылки. Ошибки Vault
показывают только origin адреса, backend и запрошенный mount/path. `browser` возвращает
ошибку выбранных credentials до запуска браузера, без анонимного/session fallback.

Пример фрагмента доверенного конфига:

```toml
[[code_hosts]]
kind = "github"
url = "https://github.com"
name = "work"
token = "{{vault.dev:kv/code/work#token}}"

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
печатает значение. Без явной ссылки jget берёт токены из окружения и файла;
строки `rbw` и `security` только называют возможные источники. Явная ссылка
`{{keyring:SERVICE/ACCOUNT}}` читает keyring. Заблокированное
хранилище инструмент не разблокирует.

Гарды: SSRF на dial и после каждого редиректа, две проверки на prompt-injection —
эвристика по скрытой разметке и сигнатуры YARA-X. Подробности и замеры — `../wiki/jget/`.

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

## Логи

`-v` (`--verbose`) включает info, `-vv` — debug, `-vvv` — trace.
Без флага печатаются только предупреждения и ошибки. Все события идут в stderr
как `jget: <уровень>: <сообщение>`; stdout и коды выхода не меняются.
Логи содержат метаданные операций, но не токены, пароли, тела ответов или SQL-текст.

## Для агента

Скилл лежит внутри пакета: `$out/share/jget/skills/jget/SKILL.md`. Как подключить его
к pi agent или zcode — [`../llms.txt`](../llms.txt).

## Разработка

```sh
make -C .. jget-test           # go test ./jget/... (cgo, нужен nix develop)
make -C .. jget-integration    # живые сети: публичные URL и code hosts
```
