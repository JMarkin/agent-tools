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

## Для агента

Скилл лежит внутри пакета: `$out/share/jconf/skills/jconf/SKILL.md`. Как подключить
его к pi agent или zcode — [`../llms.txt`](../llms.txt).
