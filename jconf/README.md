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

Первый запуск с терминалом спрашивает URL, токен и имя таргета, пишет
`./.jconf/config.toml` (каталог `0700`, файл `0600`) и создаёт рядом `.jconf/.gitignore`.
Без терминала сразу код `3` и подсказка про `JCONF_CONFIG`.

Токен из окружения — `JCONF_<TARGET>_TOKEN` (`prod-eu` → `JCONF_PROD_EU_TOKEN`) —
перекрывает `token` в файле, но не применяется к конфигу, найденному в текущем каталоге:
чужой репозиторий мог бы увести секрет на свой URL. Разрешить — назвать файл явно.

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
