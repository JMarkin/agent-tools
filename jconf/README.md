# jconf

Confluence Server / Data Center для агента: страницы, комментарии, вложения, метки,
CQL-поиск. Текст дешёвый по токенам, JSON по запросу, коды выхода стабильные.

```sh
jconf page get --space DEV --title Runbook
jconf search 'space = DEV and label = ops' --cql
```

## Установка

```sh
nix profile install github:JMarkin/agent-tools#jconf
gh release download --repo JMarkin/agent-tools --pattern 'jconf-*-linux-amd64.tar.gz'
```

Модуль: `programs.jconf.enable = true;` — есть и для home-manager, и для NixOS. Остальные
платформы и архивы — [releases](https://github.com/JMarkin/agent-tools/releases).

## Конфиг

Первый найденный файл выигрывает: `--config`, `$JCONF_CONFIG`, `./.jconf/config.toml`,
`$XDG_CONFIG_HOME/jconf/config.toml`, `~/.config/jconf/config.toml`. Явный путь дальше
не проваливается: нет файла — ошибка, без вопросов и без создания файла.

```toml
default = "prod"

[targets.prod]
url = "https://confluence.internal"   # без суффикса /rest/api
timeout = "30s"
max_download = "52428800"
```

### Ссылки на секреты

Поле `targets.<имя>.token` принимает ссылку вместо токена.
`--token` перекрывает её.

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
[targets.prod]
url = "https://confluence.example.com"
token = "{{vault:kv/confluence/prod#token}}"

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

Первый запуск без конфига ничего не спрашивает и файл не создаёт: код `3`, прежняя
диагностика `no config at <путь>` и подсказка `jconf config init`. Файл создаёт только
`config init`: спрашивает URL, токен и имя таргета, пишет `./.jconf/config.toml` (каталог
`0700`, файл `0600`) и, если путь не покрыт git-ignore, кладёт рядом `.jconf/.gitignore`.
Без терминала — код `3`, ничего не создано.

```sh
jconf config                       # он же config show: путь и значения с источником
jconf config path                  # только путь, ничего не создаёт
jconf config set targets.prod.timeout="30s"
jconf config unset targets.prod.max_download
jconf config init                  # вопросы про URL, токен и имя таргета
jconf config edit                  # $VISUAL/$EDITOR; комментарии и порядок остаются
jconf config show --global         # пользовательский файл, --local — ./.jconf/config.toml
jconf auth status                  # откуда возьмётся токен, без значения
```

`config show` печатает `path = <путь>`, дальше ключи по алфавиту `key = value # origin`
(`file`, `default`, `env`, `flag`); токен — `<masked>`. `--global` и `--local` вместе —
ошибка использования. `config set` применяет пачку целиком или никак и пересобирает файл,
поэтому комментарии и порядок теряются; `config edit` их сохраняет.

Токен ищется по порядку: `--token`, keyring (`rbw`, затем macOS keychain; service `jconf`,
account — имя таргета), `JCONF_<TARGET>_TOKEN`, `token` в файле. Keyring и переменная
работают только с доверенным файлом — тем, что назван `--config` или `JCONF_CONFIG`, лежит
в XDG или `$HOME`. Заблокированное хранилище инструмент не разблокирует: диагностика зовёт
`rbw unlock` в своём терминале, и запуск идёт дальше по следующим источникам. `auth status`
перечисляет источники каждого токена со статусом (`selected`, `unavailable`, `locked`,
`not applicable (untrusted config)`, `not tried`) и никогда не печатает значение.

## Команды

`<ref>` — числовой id, URL страницы (`/pages/<id>/<Title>`, `viewpage.action?pageId=<id>`,
`/x/<token>`) или пара `--space K --title T`.

```sh
jconf page get --space DEV --title Runbook -o runbook.md
jconf page children 123456789 --content
jconf page update 123456789 --section "Deploy" --body-file deploy.md
jconf comment list 123456789 --all
jconf attachment download 123456789 --all -o ./files
jconf label add 123456789 ops
jconf search 'space = DEV and label = ops' --cql
jconf search deploy --limit 10
```

Группы: `page`, `comment`, `attachment`, `label`, `search`. Полный список и флаги —
`jconf --help`, коды выхода — [`../skills/jconf/SKILL.md`](../skills/jconf/SKILL.md).

### Как читать длинные страницы

```sh
jconf page get 123 --path
jconf page get 123 --offline --toc
jconf page get 123 --offline --section Deploy
jconf page get 123 --offline --lines 2:6 -o fragment.md
```

Начните с `--path`: команда покажет метаданные и путь к полному Markdown.
Читайте файл локально, не редактируйте его. При повторном запросе jconf
проверяет версию и скачивает тело только при необходимости.
`--offline` читает снимок без сети и токена. `--no-cache` запрашивает
страницу напрямую, не читает и не обновляет снимок.

Проектный кэш: `.jconf/cache/<target>/<id>.md`. Пользовательский:
`$XDG_CONFIG_HOME/jconf/cache/<target>/<id>.md`, обычно под `~/.config`.
Права каталогов 0700, файлов 0600. Не добавляйте их в Git.
В репозитории нужен `git` в PATH: jconf проверяет правила исключения кэша.
Используйте отдельный target для каждого сервера и аккаунта.
**Отзыв доступа не удаляет локальную копию.** При смене аккаунта
удалите старый кэш после проверки пути и сохранности нужных копий.

Метки `:miss`, `:hit`, `:refreshed` означают первую загрузку, подтверждение
и замену версии. `:offline` и `:no-cache` отражают явный режим.
При сбое сервера, даже 403 или 404, команда может вернуть старую
страницу с кодом 0 и метками `:stale :error:403` или другой причиной.
Не используйте её для правок.

Один селектор на запрос Markdown. `--lines` принимает `N`, `A:B`, `:B`, `A:`.
Строки с единицы, включая пустые и обе границы. `--toc` показывает диапазоны.
`--section` требует точного уникального заголовка и включает подразделы.
`:partial` означает выборку, `:truncated` — сокращение stdout
(по умолчанию 20 000 байт, `--max-bytes 0` снимает лимит).
`-o` сохраняет весь фрагмент, а путь кэша ведёт к целой странице.

### Частичное обновление

```sh
jconf page get 123 --no-cache
jconf page update 123 --version 8 --old-text "port: 8080" --new-text "port: 9090" --dry-run --max-bytes 0
jconf page update 123 --version 8 --lines 5:7 --body-file replacement.md --dry-run --max-bytes 0
```

Подставьте актуальную версию. Это два независимых примера.
Проверьте весь запрос, затем уберите `--dry-run` только у нужного варианта.
Используйте ID или URL этого сервера в пределах его базового пути.
Текст должен встретиться ровно один раз в простом текстовом узле;
пустой `--new-text ''` удаляет совпадение. Строками заменяйте только
целые простые абзацы. Неоднозначные правки и пересечения с макросами
команда отклоняет (2). При конфликте (7) прочитайте страницу заново.
Если публикация прошла, но кэш не обновился, не повторяйте запись.

## Логи

`-v` (`--verbose`) включает info, `-vv` — debug, `-vvv` — trace.
Без флага печатаются только предупреждения и ошибки. Все события идут в stderr
как `jconf: <уровень>: <сообщение>`; stdout и коды выхода не меняются.
Логи содержат метаданные операций, но не токены, пароли, тела ответов или SQL-текст.

## Для агента

Скилл лежит внутри пакета: `$out/share/jconf/skills/jconf/SKILL.md`. Как подключить
его к pi agent или zcode — [`../llms.txt`](../llms.txt).

## Разработка

```sh
make -C .. jconf-test     # go test ./jconf/...
```
