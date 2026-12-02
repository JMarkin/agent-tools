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
`JGET_OTP_<NAME>_SECRET`.

Гарды: SSRF на dial и после каждого редиректа, две проверки на prompt-injection —
эвристика по скрытой разметке и сигнатуры YARA-X. Подробности и замеры — `../wiki/jget/`.

## Для агента

Скилл лежит внутри пакета: `$out/share/jget/skills/jget/SKILL.md`. Как подключить его
к pi agent или zcode — [`../llms.txt`](../llms.txt).
