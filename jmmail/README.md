# jmmail

Почта только на чтение: EWS и IMAP, локальный кэш SQLite, полнотекстовый поиск.
Не помечает прочитанным, не перемещает, не удаляет, не отправляет.

```sh
jmmail snap        # неотвеченное, свежие письма, календарь — одним вызовом
jmmail search "договор"
```

## Установка

```sh
nix profile install github:JMarkin/agent-tools#jmmail
gh release download --repo JMarkin/agent-tools --pattern 'jmmail-*-linux-amd64.tar.gz'
```

## Настройка

`~/.config/jmmail/config.toml` или путь в `JMMMAIL_CONFIG`. Адресов серверов в коде нет.

```toml
default_account = "work"

[accounts.work]
protocol = "ews"                          # "ews" | "imap"
email = "user@example.com"
folders = ["Inbox", "Sent"]               # по умолчанию Inbox + Sent
body_days = 30
sync_interval = "5m"

[accounts.work.ews]
url = "https://mail.example.com/EWS/Exchange.asmx"
domain = "EXAMPLE"
auth = ["ntlm", "basic"]

[accounts.personal]
protocol = "imap"
email = "user@example.com"

[accounts.personal.imap]
host = "imap.example.com"
port = 993
tls = "implicit"                          # implicit | starttls | none
username = "user@example.com"
```

Пароль: `JMMMAIL_<ACCOUNT>_PASSWORD` (аккаунт в верхнем регистре, `-` → `_`), иначе
macOS keychain (`security add-generic-password -s jmmail -a user@example.com -w`).
`jmmail status` показывает источник пароля, но никогда сам пароль.

## Команды

```sh
jmmail sync --resync                          # пересобрать кэш
jmmail list --unread --limit 10               # заголовки, без сети
jmmail read 9f3c2a1                           # письмо, тело plain text
jmmail conversation 9f3c2a1                   # вся переписка из кэша, без сети
jmmail attachment 9f3c2a1 report.pdf          # вложение текстом или файлом
jmmail folders                                # папки и счётчики
jmmail calendar --start 2026-11-01 --end 2026-11-30   # только EWS
jmmail tasks                                  # только EWS
```

`-f json` / `-f jsonl` — когда нужна структура. `--sync auto|never|force` управляет
синхронизацией перед командой: `auto` — синк устаревшего кэша, `never` — только кэш,
`force` — ошибка, если сервер не отвечает. `JMMMAIL_BUDGET` ограничивает размер ответа.

Коды выхода: `0` ok (включая офлайн-ответ), `2` конфиг, `3` auth, `4` сервер недоступен,
`5` не найдено, `6` команда не поддерживается протоколом, `7` кэш занят другим процессом.
Подробности — [`../skills/jmmail/SKILL.md`](../skills/jmmail/SKILL.md).

## Для агента

Скилл лежит внутри пакета: `$out/share/jmmail/skills/jmmail/SKILL.md`. Как подключить
его к pi agent или zcode — [`../llms.txt`](../llms.txt).
