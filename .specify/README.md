# Spec Kit — флоу работы в этом репо

Spec Kit управляет жизненным циклом фичи через артефакты: `spec.md` → `plan.md`
→ `tasks.md` → код. Каждый шаг делает отдельная команда. Хуки (`extensions.yml`)
автоматизируют передачу контекста между шагами.

Текущая фича: см. `feature.json` (поле `feature_directory`).

Integration: та, что выбрана в `integration.json` (см. `specify integration use`).
Команды лежат в директории вашего агента (`.opencode/commands/`, `.pi/prompts/`,
`.agents/skills/`, `.claude/skills/`, `.cursor/skills/`).

## Визуализация

```mermaid
flowchart TD
    Q["0. /speckit.wiki.query<br/>достать контекст из wiki"]
    S["1. /speckit-specify<br/>создать spec.md"]
    CL["2. /speckit-clarify<br/>до 5 вопросов к спеке"]
    P["3. /speckit-plan<br/>технические решения"]
    T["4. /speckit-tasks<br/>декомпозиция в задачи"]
    A{"5. /speckit-analyze?<br/>(optional)"}
    I["6. /speckit-implement<br/>выполнение задач"]
    PUSH["7. git push → MR/PR"]
    REV["8a. /gitlab-review-fetch<br/>прочитать ревью"]
    FIX["правка кода"]
    RES["8b. /gitlab-review-resolve<br/>закрыть треды"]

    Q --> S
    S -. "hook: agent-context.update<br/>(mandatory)" .-> CL
    CL --> P
    P -. "hook: wiki.ingest<br/>(optional)" .-> T
    T --> A
    A -->|опционально| I
    A -->|skip| I
    I -. "hooks после implement:<br/>cleanup.run (mandatory)<br/>artifacts.generate (mandatory)<br/>wiki.ingest (mandatory)<br/>gitlab-review.fetch (optional)" .-> PUSH
    PUSH --> REV
    REV --> FIX
    FIX --> RES

    classDef cmd fill:#e8f0fe,stroke:#1a73e8,stroke-width:1px;
    classDef decision fill:#fff4e8,stroke:#f5a623,stroke-width:1px;
    classDef external fill:#f6fef8,stroke:#1e8e3e,stroke-width:1px;
    class Q,S,CL,P,T,I cmd;
    class A decision;
    class PUSH,REV,RES,FIX external;
```

## Шаги

| # | Команда | Артефакт | Хук после |
| --- | --- | --- | --- |
| 0 | `/speckit.wiki.query` | ответ с цитатами из `wiki/pages/*` | — |
| 1 | `/speckit-specify` | `specs/<task-name>/spec.md` + `checklists/requirements.md` | `agent-context.update` (mandatory) |
| 2 | `/speckit-clarify` | апдейт `spec.md`, секция `## Clarifications` | — |
| 3 | `/speckit-plan` | `plan.md` | `wiki.ingest` (optional) |
| 4 | `/speckit-tasks` | `tasks.md` (dependency-ordered) | — |
| 5 | `/speckit-analyze` *(опционально)* | отчёт по consistency spec↔plan↔tasks | — |
| 6 | `/speckit-implement` | код + чекбоксы в `tasks.md` | `cleanup.run` → `artifacts.generate` → `wiki.ingest` → `gitlab-review.fetch` |
| 7 | `git push` + создание MR/PR | MR/PR | — |
| 8a | `/gitlab-review-fetch` | JSON с unresolved threads | — |
| 8b | `/gitlab-review-resolve` | закрывает треды через `glab api PUT` | — |

> Шаги 8a/8b работают только с GitLab (`glab` CLI). Для GitHub используйте
> встроенный ревью в PR.

### Что делает каждый шаг

**0. `/speckit.wiki.query`** — достать накопленные знания по теме фичи из
`wiki/pages/*`. Отвечает только из wiki, при пробелах предлагает ингест.

**1. `/speckit-specify`** — создаёт директорию фичи `specs/<task-name>/` и
`spec.md` из шаблона. Фокус на WHAT/WHY, без HOW. Генерирует чеклист качества в
`checklists/requirements.md`.

**2. `/speckit-clarify`** — сканирует спеку по таксономии. Задаёт до 5 вопросов
по одному, с рекомендацией. После каждого ответа интегрирует в `spec.md`.

**3. `/speckit-plan`** — генерирует `plan.md`: tech stack, библиотеки, структура
кодаб подход к тестам. Опциональный хук `wiki.ingest` закомпаундил research в wiki.

**4. `/speckit-tasks`** — декомпозирует `plan.md` в `tasks.md`: последовательные
задачи с зависимостями, каждая с acceptance criteria.

**5. `/speckit-analyze`** *(опционально)* — cross-artifact проверка: противоречия,
дубли, пробелы между `spec.md`, `plan.md`, `tasks.md`.

**6. `/speckit-implement`** — выполняет задачи из `tasks.md` по порядку. После
прохода срабатывают post-hooks:

- `cleanup.run` (mandatory) — ревьёт изменения, ищет tech debt
- `artifacts.generate` (mandatory) — создаёт `review.md` и `testing.md`
- `wiki.ingest` (mandatory) — сохраняет learnings фичи в wiki
- `gitlab-review.fetch` (optional) — тянет unresolved threads из MR

**7. Push и MR/PR** — `git push -u origin <branch>` + создание MR/PR.

**8a/8b.** — только для GitLab: чтение и закрытие review threads через `glab`.

## Conflict Fix workflow (`conflict-resolve`)

Воркфлоу для фикса merge-конфликтов в текущей ветке — без интерактива,
работает и в CI. Цепочка: `detect → specify → plan → implement → cleanup →
artifacts`.

Запуск:

```bash
specify workflow run conflict-resolve      # без вопросов, файлы детектятся сами
specify workflow run conflict-resolve -i spec="описание ситуации"
```

| Шаг | Что делает |
| --- | --- |
| `detect` | конфликтные файлы (`git diff --diff-filter=U`) + ветка. Нет конфликтов → done |
| `scaffold` | создаёт `specs/conflict-<branch>/conflict-resolution.md` (шаблон: ветка, файлы, секция «Что делаем») |
| `checkpoint` | файл не заполнен → fail: заполни `conflict-resolution.md`, затем `specify workflow resume <run_id>` |
| `specify` | spec.md из `conflict-resolution.md` (неинтерактивно) |
| `plan` | план резолва из spec.md + conflict-resolution.md |
| `implement` | резолв: merge default branch → resolve (обе стороны) → quality gates → commit |
| `cleanup` / `artifacts` | ревью + `review.md`/`testing.md` |

`conflict-resolution.md` — единственная точка ввода человека: заполняешь
намерение (что сохраняем, что отбрасываем, какие файлы решаем вручную).
Воркфлоу остальное делает сам. В CI шаг `checkpoint` останавливает job, пока
файл не заполнен; после заполнения продолжи с `specify workflow resume`.

## Вспомогательные команды

| Команда | Назначение |
| --- | --- |
| `/speckit-constitution` | ведёт `.specify/memory/constitution.md` — принципы и ограничения проекта |
| `/speckit-converge` | сверяет код со спекой и добавляет незавершённые задачи в `tasks.md` |
| `/speckit-checklist` | генерирует кастомный чеклист под требования фичи |
| `/speckit-taskstoissues` | экспортирует задачи в tracker issues |
| `/speckit.wiki.ingest` | ручной ингест источника в wiki (source → pages) |
| `/speckit.wiki.lint` | проверка wiki: противоречия, orphan-страницы, устаревшие утверждения |
| `/speckit.wiki.init` | инициализация структуры wiki |
| `/speckit.wiki.status` | сводка по состоянию wiki |

## Структура `.specify/`

```
.specify/
├── README.md                 этот файл
├── feature.json              текущая директория фичи
├── extensions.yml            установленные расширения и хуки
├── integration.json          конфиг integration (активный агент)
├── init-options.json         опции инициализации
├── templates/                шаблоны spec/plan/tasks/checklist/...
├── workflows/                воркфлоу speckit (workflow.yml)
├── extensions/               установленные расширения
│   ├── agent-context/        обновление AGENTS.md после specify/plan
│   ├── artifacts/            генерация review.md, testing.md
│   ├── cleanup/              post-implement ревью tech debt
│   ├── gitlab-review/        интеграция с GitLab MR (glab)
│   └── wiki/                 LLM-maintained wiki (ingest/query/lint)
├── memory/                   constitution.md и накопленный контекст
├── integrations/             манифесты установленных интеграций
└── scripts/                  bash-скрипты для setup/prereq checks
```

## Артефакты фичи

После полного цикла в `specs/<task-name>/`:

```
specs/<task-name>/
├── spec.md                   что и зачем (из specify + clarify)
├── plan.md                   как (из plan)
├── tasks.md                  декомпозиция с чекбоксами
├── research.md               исследования (опционально, до plan)
├── checklists/
│   └── requirements.md       чеклист качества спеки
├── review.md                 ревью изменений (из artifacts)
└── testing.md                стратегия тестирования (из artifacts)
```

## Требования

- **Spec Kit** v0.8.5+ (см. `workflows/speckit/workflow.yml`)
- **glab** CLI — только для шагов 8a/8b (GitLab). Ставится отдельно,
  авторизуется через `glab auth login`
