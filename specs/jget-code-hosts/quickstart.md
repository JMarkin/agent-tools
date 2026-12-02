# Quickstart: reading a repository on any code host

**Feature**: [spec.md](./spec.md) | Owner-facing, Russian, mirrors `jget/README.md`.

## 1. Объявить хосты

`~/.config/jget/settings.toml` (или `.jget/settings.toml` в проекте):

```toml
[[code_hosts]]
kind = "github"
url  = "https://github.com"

[[code_hosts]]
kind  = "gitlab"
url   = "https://gitlab.example.com"
name  = "corp"
# token берётся из JGET_CORP_TOKEN

[[code_hosts]]
kind  = "gitlab"
url   = "https://gitlab.com"
name  = "public"

[[code_hosts]]
kind = "forgejo"
url  = "https://code.example.com"
name = "home"

[[code_hosts]]
kind = "gitea"
url  = "https://gitea.example.org"
name = "work"
```

Токен в файл не пишется: `JGET_CORP_TOKEN`, `JGET_HOME_TOKEN`, `JGET_WORK_TOKEN`.
Без `name` — `JGET_<KIND>_TOKEN`, например `JGET_GITLAB_TOKEN`.

## 2. Прочитать

```bash
jget https://gitlab.example.com/team/app/-/blob/main/cmd/serve.go
jget https://gitlab.example.com/team/app/-/tree/main/internal
jget https://code.example.com/team/app/src/branch/main/README.md
jget https://gitea.example.org/team/app
```

Один и тот же ответ на всех хостах: файл в ограде с языком, таблица каталога,
корень с описанием, дефолтной веткой, листингом и README.

## 3. Проверить, что токен ушёл куда надо

```bash
jget --print-config | grep -A4 'code_hosts'   # токены редактрированы
jget --meta https://gitlab.example.com/team/app/-/blob/main/go.mod | grep source
```

`source` называет источник токена (`JGET_CORP_TOKEN`, `[github]`, `project`,
`user`) и никогда — значение.

## 4. Отказы

| Что видно | exit | Что делать |
|---|---|---|
| `not found: <endpoint>, or not visible to credential <source>` | 4 | проверить путь/ревизию; для приватного — токен |
| `credential rejected` | 5 | токен не тот, истёк, без нужного scope |
| `quota exhausted, resets …` | 6 | подождать до указанного времени |
| `network` | 8 | прокси, DNS, TLS |

404 вместо 403 — нормально: так хост не даёт прощупывать приватные репозитории.

Хост, объявленный в `code_hosts`, доступен и на приватном адресе: объявление — это
и есть разрешение. Необъявленный приватный адрес по-прежнему отказывает.

## 5. Живая проверка (у владельца, не в CI)

```bash
nix develop --command make -C jget codehosts-live
```

Печатает по строке на хост и на класс отказа. Переменные — в
`jget/tests/codehosts_live_test.go`, значения в env, не в файле.
