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

Модуль: `programs.jmmail.enable = true;` — есть и для home-manager, и для NixOS. Остальные
платформы и архивы — [releases](https://github.com/JMarkin/agent-tools/releases).

## Конфиг

`~/.config/jmmail/config.toml` или путь в `JMMMAIL_CONFIG`. Адресов серверов в коде нет.

### Ссылки на секреты

Поле `accounts.<имя>.password` принимает ссылку вместо пароля.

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
[accounts.work]
password = "{{vault:kv/mail/work#password}}"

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

Длительности пишутся с единицей (`30s`, `1m`), обычным числом — нет.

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

Пароль ищется по порядку: keyring, затем `JMMMAIL_<ACCOUNT>_PASSWORD` (аккаунт в верхнем
регистре, `-` → `_`), затем `password` в файле. Keyring — это `rbw` (service `jmmail`,
account — email), а на macOS после него `security add-generic-password -s jmmail -a user@example.com -w`.
Переменная и keyring работают только для доверенного файла: `--config`, `JMMMAIL_CONFIG`,
XDG или домашний каталог. Заблокированное хранилище инструмент не разблокирует: диагностика
зовёт `rbw unlock`, а попытка идёт дальше по следующим источникам. `jmmail status`
показывает источник пароля, `jmmail auth status` — все источники со статусом; значение не
печатает ни один из них.

Конфиг правится командами:

```sh
jmmail config                      # он же config show: путь и значения с источником
jmmail config path                 # только путь, ничего не создаёт
jmmail config set accounts.work.body_days=14
jmmail config unset accounts.work.sync_interval
jmmail config init                 # вопросы про аккаунт, протокол, email, endpoint, пароль
jmmail config edit                 # $VISUAL/$EDITOR; комментарии и порядок остаются
jmmail config show --global        # пользовательский файл, --local — ./.jmmail/config.toml
jmmail auth status                 # откуда возьмётся пароль, без значения
```

`config show` печатает `path = <путь>`, дальше ключи по алфавиту `key = value # origin`
(`file`, `default`, `env`, `flag`); пароль — `<masked>`. Файла нет — дефолты и код 0.
`--global` и `--local` вместе — ошибка использования. `config set` применяет пачку целиком
или никак и пересобирает файл, поэтому комментарии и порядок теряются; `config edit` их
сохраняет. Конфига нет — обычная команда не спрашивает и ничего не создаёт: прежняя
диагностика плюс подсказка про `jmmail config init`.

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
`force` — ошибка, если сервер не отвечает. `attachment --to <путь>` сохраняет сырые байты.
`JMMMAIL_BUDGET` ограничивает размер ответа.

Коды выхода, флаги и форматы — [`../skills/jmmail/SKILL.md`](../skills/jmmail/SKILL.md).

### Как прочитать часть письма

```sh
jmmail read 9f3c2a1 --toc
jmmail read 9f3c2a1 --section "Итоги"
jmmail read 9f3c2a1 --lines 120:140
jmmail read 9f3c2a1 --sync never --lines 5: --body-bytes 800
```

Выберите один режим: `--toc`, `--section` или `--lines`.
Оглавление показывает диапазоны строк и уровни заголовков Markdown
или HTML (`h1`–`h6`). Если заголовков нет, тело ответа пустое.
Раздел включает заголовок и подразделы. Название должно совпасть
точно, с учётом регистра, и встретиться один раз. Иначе код 2.

Для навигации по HTML нужен исходный MIME. Если кэш хранит только
текст, команда запросит письмо заново или вернёт код 4 с `--sync never`.
Обычное чтение и `--lines` не добавляют к заголовкам символы `#`.

`read --lines` считает строки с единицы в обычном тексте после преобразования
HTML. Заголовки и вложения не входят в нумерацию. Укажите один диапазон:
`N`, `A:B`, `:B` или `A:`. Обе границы входят в выборку. Неверный диапазон — код 2.

При любом из трёх режимов с `--sync never` команда не запрашивает письмо с сервера.
Если тела нет в кэше, код 4. В других режимах команда может загрузить
письмо целиком. После успешного вывода она сохраняет полное тело и MIME.
Письмо не меняет статус прочтения.

Сначала команда выбирает фрагмент, затем применяет `--body-bytes`
(4000 по умолчанию, 0 без ограничения). `JMMMAIL_BUDGET` ограничивает весь
ответ в байтах, включая метаданные и экранирование JSON. Если не помещаются
даже метаданные, код 3. При сокращении тела проверьте stderr и
`message.truncated`. Сама выборка не означает сокращения.

## Логи

`-v` (`--verbose`) включает info, `-vv` — debug, `-vvv` — trace.
Без флага печатаются только предупреждения и ошибки. Все события идут в stderr
как `jmmail: <уровень>: <сообщение>`; stdout и коды выхода не меняются.
Логи содержат метаданные операций, но не токены, пароли, тела ответов или SQL-текст.
`JMMMAIL_DEBUG` включает безопасный trace EWS, без сырых HTTP-дампов.

## Для агента

Скилл лежит внутри пакета: `$out/share/jmmail/skills/jmmail/SKILL.md`. Как подключить
его к pi agent или zcode — [`../llms.txt`](../llms.txt).

## Разработка

```sh
make -C .. jmmail-test        # go test ./jmmail/... (живые тесты пропускаются)
make -C .. jmmail-test-live   # живой контур: нужны EWS или IMAP и пароль
```
