# jmmail

Read-only почтовый CLI для LLM-агентов: **Exchange (EWS)** и **IMAP**, офлайн-кеш
в SQLite, компактный вывод. Один статический бинарник без cgo.

## Зачем

Агент читает почту shell-командами вместо MCP-инструментов: ноль контекста на
описание API, минимум токенов на ответ, работа без сети из локального кеша.
jmmail **ничего не пишет на сервер**: не ставит «прочитано», не перемещает,
не удаляет и не отправляет письма.

## Установка

```bash
nix build .#          # или
nix profile install .#
```

Модули: `homeManagerModules.default` (`programs.jmmail.*`),
`nixosModules.default`, `darwinModules.default`.

Скилл для агента лежит внутри пакета — `${programs.jmmail.package}/share/jmmail/skills`.
Свой `$HOME` модуль не трогает: путь добавляется в конфиг агента
(pi: `settings.json.skills`, см. `home/programs/ai/pi/default.nix` в dotfiles).

## Настройка

Никаких адресов серверов в коде нет — всё в конфиге:

`~/.config/jmmail/config.toml` (или путь в `JMMMAIL_CONFIG`):

```toml
default_account = "work"

[accounts.work]
protocol = "ews"                            # "ews" | "imap"
email = "user@example.com"
folders = ["Inbox", "Sent"]                 # по умолчанию Inbox + Sent
body_days = 30                              # окно, за которое синхронизируются тела
sync_interval = "5m"
max_cached_mime = "1MiB"

[accounts.work.ews]
url = "https://mail.example.com/EWS/Exchange.asmx"   # обязателен, дефолта нет
domain = "EXAMPLE"                                    # опционально: кандидат EXAMPLE\user
auth = ["ntlm", "basic"]

[accounts.personal]
protocol = "imap"
email = "user@example.com"

[accounts.personal.imap]
host = "imap.example.com"
port = 993
tls = "implicit"                            # implicit | starttls | none
username = "user@example.com"
```

Пароль берётся в таком порядке:

1. `JMMMAIL_<ACCOUNT>_PASSWORD` (имя аккаунта в верхнем регистре, `-` → `_`)
2. macOS keychain: `security add-generic-password -s jmmail -a user@example.com -w`
3. поле `password` в секции аккаунта (не рекомендуется)

`jmmail status` показывает источник пароля, но никогда сам пароль.

## Команды

```bash
jmmail list --unread --limit 10          # заголовки из кеша/после синка
jmmail search "договор" --field any      # FTS5 по кешу
jmmail read 9f3c2a1                      # письмо, тело в plain text
jmmail attachment 9f3c2a1 report.pdf     # вложение как текст или файлом
jmmail sync --resync                     # полная пересборка кеша
jmmail folders                           # папки и счётчики, без сети
jmmail status                            # аккаунт, endpoint, кеш
jmmail snap                              # контекст одним вызовом
jmmail calendar --start 2026-11-01 --end 2026-11-30   # только EWS
jmmail contacts "петров"                              # только EWS
jmmail tasks                                          # только EWS
```

Вывод по умолчанию — компактные строки:

```
9f3c2a1 2026-11-12T09:14 [u] Ivan Petrov <ip@example.com>  Re: доступ к стенду
```

`-f json` / `-f jsonl` — когда нужна структура. `JMMMAIL_BUDGET` ограничивает
размер ответа в байтах, обрезка сообщается в stderr (`note: ... truncated`).

Коды выхода: `0` ok (в том числе офлайн-ответ), `2` конфиг/секрет, `3` auth,
`4` сервер недоступен, `5` не найдено, `6` команда не поддерживается
протоколом, `7` кеш занят другим процессом (в сообщении его pid).

Флаг `--sync auto|never|force` управляет синхронизацией перед командой:
`auto` — синк устаревшего кеша, `never` — только кеш, `force` — ошибка 4,
если сервер не отвечает.

## Автодополнение

Пакет из nix сам ставит автодополнение для bash, zsh и fish в
`share/bash-completion/completions`, `share/zsh/site-functions` и
`share/fish/vendor_completions.d` — эти пути nix подключает в окружение,
дополнительно ничего настраивать не надо.

Без nix включите генератор командой оболочки:

```bash
source <(jmmail completion bash)   # zsh: source <(jmmail completion zsh)
```

Значения флагов подсказываются из реальных данных: `-a` — аккаунты из конфига,
`--folder` — папки из локального кеша (без сети).

## Разработка

```bash
nix develop      # или direnv allow
make test        # юнит-тесты, без сети
make lint
make check       # lint + тесты + покрытие 80 % на пакет + cross-build
```

Живые тесты требуют реальной учётки и запускаются только владельцем:

```bash
JMMMAIL_TEST_EWS_URL=... JMMMAIL_TEST_IMAP_HOST=... make test-live
```

Спецификация и план: `specs/001-mail-readonly-cli/`.
