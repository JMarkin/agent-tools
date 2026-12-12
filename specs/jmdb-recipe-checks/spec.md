# Feature Specification: jmdb SQL Recipes

**Feature Branch**: `feat/jmdb-recipe-checks`

**Created**: 2025-12-04

**Status**: Draft

**Input**: User description: "at the jmdb level, add an option to use recipes — config-level embedded SQL scripts needed for default checks; this list https://github.com/dataegret/pg-utils" (clarified: recipes are `.sql` files merged from XDG then project directory, a curated set from pg-utils ships by default, `audit` stays as it is and does not become a recipe)

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Run a shipped PostgreSQL check without writing SQL (Priority: P1)

An operator or agent has an active PostgreSQL connection and needs a known check: foreign keys whose column types do not match, indexes nobody reads, bloat, blocking sessions, a query hog. Instead of recalling catalog SQL, they name a recipe. jmdb resolves the name, validates the header and the SQL, executes it against the active connection through the existing read-only query path, and prints the rows.

**Why this priority**: Shipping usable, correct SQL is the core value. Without it, files, listing and merging have nothing to serve.

**Independent Test**: On a seeded PostgreSQL test database, run each shipped recipe and confirm it returns rows matching its declared columns; run one on SQLite and confirm the refusal.

**Acceptance Scenarios**:

1. **Given** an active PostgreSQL connection and a shipped recipe, **When** the user runs the recipe by name, **Then** jmdb prints its rows in the standard result format (table or JSON per the existing flag) and exits 0.
2. **Given** a shipped recipe whose condition holds for no object, **When** the user runs it, **Then** jmdb prints an empty result and exits 0.
3. **Given** an active connection whose engine the recipe does not declare, **When** the user runs it, **Then** jmdb refuses before executing any SQL, names the recipe and its engines, and exits with a usage error.
4. **Given** a recipe that declares a minimum server version higher than the connected server, **When** the user runs it, **Then** jmdb refuses with a usage error naming both versions, and sends no recipe SQL — the version probe (`SHOW server_version_num`) is the only statement that reaches the server.
5. **Given** a recipe that declares a required extension that is not installed, **When** the user runs it, **Then** jmdb refuses with a usage error naming the extension and the `CREATE EXTENSION` command, and prints no rows.
6. **Given** no active connection, **When** the user runs any recipe, **Then** jmdb fails with the same "no active connection" error and exit code as its other query commands.
7. **Given** an unknown recipe name, **When** the user runs it, **Then** jmdb names the unknown recipe, exits with the not-found code, and points at the listing command.
8. **Given** a recipe whose SQL the server rejects, **When** the user runs it, **Then** jmdb reports a SQL error that includes the recipe name and prints no partial rows.

---

### User Story 2 - Keep house checks next to the connections (Priority: P1)

A team has checks of its own — a tenant table that must always be partitioned, a status column that must never be null. They drop `.sql` files into the project's recipe directory, committing them with the repository, and run them by name like shipped recipes. A recipe file placed there with the same name as a shipped one replaces it for everyone working in that repository, and the listing says so.

**Why this priority**: A catalog nobody can extend is a museum. File-based recipes are only worth building if the team's checks live in the same namespace.

**Independent Test**: Add one team recipe file to the project directory and one to the user config directory, then list and run both.

**Acceptance Scenarios**:

1. **Given** a recipe file in the project recipe directory, **When** the user runs its name, **Then** its SQL executes against the active connection.
2. **Given** the same recipe name in the user-level and the project recipe directory, **When** the user lists or runs it, **Then** the project file wins and the listing marks it as overridden.
3. **Given** the same name shipped in the binary and defined in a recipe directory, **When** the user lists recipes, **Then** the name appears once, sourced from the file, marked as overriding the shipped recipe.
4. **Given** a recipe file with a malformed or missing header, **When** the user lists recipes, **Then** jmdb names the file and the missing key on stderr, prints every healthy recipe to stdout, and exits with the config code.
5. **Given** a healthy recipe and an unrelated broken recipe file, **When** the user runs the healthy one, **Then** the rows are printed and the exit code is 0, with the broken file reported on stderr only.
5. **Given** a recipe file whose body is not exactly one read-only statement, **When** the user lists or runs it, **Then** jmdb refuses to load it as a recipe, names the file, and never sends the statement.
6. **Given** a recipe directory that does not exist, **When** the user lists recipes, **Then** shipped recipes still list and no error is reported.

---

### User Story 3 - Discover what is available (Priority: P2)

An agent that does not know the catalog asks jmdb what exists, sees which recipes apply to the current engine, reads one recipe's header and SQL, and only then runs it by name. Output is stable and machine-readable so the agent never guesses a name.

**Why this priority**: Important for agents, and cheap once the catalog exists, but a user who knows a name can work without it.

**Independent Test**: List recipes with and without the machine-readable flag; fetch one recipe's details with no database connection at all.

**Acceptance Scenarios**:

1. **Given** shipped and file recipes, **When** the user lists recipes, **Then** each name appears once with engine list, origin (shipped or file), cost class and the one-line description.
2. **Given** the machine-readable flag, **When** the user lists recipes, **Then** jmdb emits a single JSON array of objects carrying name, engines, origin, version floor, required extensions, cost, upstream source and the SQL text.
3. **Given** any recipe name, **When** the user asks for its details, **Then** jmdb prints the header fields and the full SQL, and requires no database connection.
4. **Given** the engine filter, **When** the user lists recipes, **Then** only recipes declaring that engine are shown.

---

### Edge Cases

- Two shipped recipes differ only by server version (a pre-12 and a 12+ progress query): both ship as separate names, and the version floor decides which one the user may run; the listing never silently hides one.
- A recipe file name and its header name disagree: the header wins for loading, and the mismatch is reported as a config error naming both.
- Duplicate names inside one directory: report a config error naming the file and the collision, and load neither.
- Recipe SQL returns a very large result: the existing row limit and byte cap apply unchanged.
- Recipe body contains two statements separated by a semicolon inside a string literal: the load-time check must accept it; a real second statement must be rejected.
- A recipe whose header declares an engine other than postgres and a `requires: extension` line: rejected at load, because extensions are a PostgreSQL concept.
- A recipe file appearing in both the user directory and the project directory with different bodies but identical header names: project wins, and the listing shows the losing origin so the user knows why.
- Recipe run against a read-only connection: unchanged behavior, because recipes are read-only by contract.
- Recipe directories unreadable (permissions): report a config error naming the path; shipped recipes still list.
- A user recipe shadows a shipped name in a repository the user did not write: the SQL that runs is visible through the detail command, and the run prints the resolved origin so the substitution is never invisible.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: jmdb MUST ship a curated catalog of PostgreSQL recipes embedded in the binary, derived from `dataegret/pg-utils` `sql/`, usable offline and with no recipe directory present.
- **FR-002**: Every recipe file MUST start with a machine-readable comment header carrying at least the recipe name, its engines and a one-line description, and optionally a minimum server version, required extensions, cost class and upstream source; jmdb MUST parse the header without executing the SQL.
- **FR-003**: The header MUST record provenance for shipped recipes — upstream file name, upstream commit and license attribution — and jmdb MUST expose it in the detail and machine-readable listing output.
- **FR-004**: jmdb MUST load recipes from three sources in ascending precedence: embedded catalog, the user-level recipe directory (`$XDG_CONFIG_HOME/jmdb/recipes/`, falling back to the home config directory), and the project recipe directory (`./.jmdb/recipes/`); a later source replaces an earlier one of the same name.
- **FR-005**: Recipe files MUST be `*.sql` files where the file stem equals the header's recipe name; a mismatch, a missing required header key, or two files claiming one name in one directory MUST be reported as a config error naming the file, without blocking recipes from other sources. `list` and `show` MUST still print every healthy recipe to stdout and exit with the config code when any problem exists; `run` MUST exit 0 with rows for a healthy recipe even when unrelated files are broken, and MUST fail with the config code only when the requested recipe itself cannot be loaded.
- **FR-006**: jmdb MUST reject a recipe at load time — before opening a database connection — when its body is empty, contains more than one statement, or is not a read-only statement; the mutation check MUST apply at every nesting depth, so a data-modifying CTE (`WITH x AS (DELETE … RETURNING …) SELECT …`) is refused; the rejection MUST name the file and never send the statement to a server. The check is statement-level: a write reached through a function call (`nextval()`, `dblink_exec()`) is out of its scope, as recorded in Assumptions.
- **FR-007**: Users MUST be able to run any recipe by name against the active connection using the same read-only execution path, result formatting, row limit and byte cap as the existing single-query command.
- **FR-008**: jmdb MUST refuse before executing a recipe when the active connection's engine is not among the recipe's declared engines, when the server version is below the recipe's floor, or when a declared required extension is absent; each refusal MUST name the recipe and the unmet requirement and exit with a usage error.
- **FR-009**: Users MUST be able to list recipes and to read one recipe's header and SQL with no database connection; the listing MUST offer a machine-readable mode emitting one JSON array that includes each recipe's SQL.
- **FR-010**: The listing MUST show, per name, the resolved origin (shipped, user directory, project directory) and MUST mark names that shadow a lower-precedence source.
- **FR-011**: Running a recipe MUST NOT change the behavior, output or exit codes of any existing jmdb command; in particular the structural `audit` command keeps its current implementation and output unchanged.
- **FR-012**: A recipe whose SQL fails on the server MUST produce a SQL error carrying the recipe name, never a usage or config error, and MUST NOT emit partial rows.
- **FR-013**: The shipped catalog MUST contain only read-only single-statement SQL and MUST exclude upstream files that create objects, grant privileges, or move objects between tablespaces.
- **FR-014**: jmdb's own test suite MUST fail if any shipped recipe is malformed, if a shipped recipe's header contradicts its filename, or if its body is not a single read-only statement.
- **FR-015**: Shipped recipe output MUST be agent-oriented: stable lowercase snake_case column names, at most four columns, one row per finding, deterministic ordering, and a bounded row count, so an agent can consume a result without post-processing.
- **FR-016**: Recipes MUST take no parameters or variables in this version; a body carrying a bind placeholder (`$1`), a psql variable (`:name` outside a `::` cast) or another templating marker MUST be refused at load, and a recipe that needs a value uses a literal or a default inside its own SQL.

### Key Entities *(include if feature involves data)*

- **Recipe**: one named, single-statement read-only SQL body plus its header — name, engines, description, minimum version, required extensions, cost class, upstream source.
- **Recipe directory**: a directory of `*.sql` recipe files; the user-level one and the project-level one.
- **Catalog**: the effective set of recipes for one invocation — embedded, then user directory, then project directory applied by name, keeping for each name the winner and the origin it came from.
- **Refusal**: the pre-flight outcome when engine, version or extension requirements are unmet; it happens before any SQL is sent.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: A user who knows only the symptom reaches the corresponding output in at most two commands, writing no SQL.
- **SC-002**: 100% of shipped recipes trace to a named upstream file and show license attribution in the tool's own output.
- **SC-003**: 100% of shipped recipes declare their engines, and every engine-mismatched run is refused before a connection is opened.
- **SC-004**: Zero shipped recipes can modify data, verified by a load-time test over the entire catalog.
- **SC-005**: Adding a team recipe requires writing one file and no rebuild, and it appears in the listing on the next run.
- **SC-006**: A malformed recipe file is reported with its path and offending key in a single run, while every other recipe still lists and runs.
- **SC-007**: A shipped recipe adds under 5 ms over running the same SQL through the existing single-query command.

## Assumptions

- Users already have jmdb installed with at least one configured connection; connection setup is out of scope.
- Server-side write protection depends on the connection: the read-only transaction wraps each statement only when the connection is configured `readonly` (`jmdb/internal/driver/postgres.go:122-131`), so on a normal connection the load-time scanner is the only pre-execution guard. The scanner therefore refuses mutations at any depth, and a recipe that writes is refused before any SQL leaves the machine rather than relying on the engine.
- Recipes add no capability a user does not already have: `jmdb exec` and `jmdb q` already send arbitrary SQL to the same connection, so a project recipe file is not a new privilege boundary, only a new way to store a statement.
- Project recipe directories can arrive with a cloned repository, so a recipe's SQL may be attacker-authored. This is accepted, not gated: the body guard admits one read-only statement, the run prints its resolved origin, and the statement reaches only the database the user already chose.
- Parameter substitution, templating, a "run all" mode, result aggregation and severity classification are out of scope for this version.
- The upstream license permits redistribution with attribution; attribution text follows the repository's license file.
- Recipe output is text and JSON through the existing formatter; no new output format is introduced.

## Clarifications

- **Q1 — trust of project-level definitions**: answered in chat. Recipes are plain read-only SQL with no new capability over the existing query command, so project directories are not gated; a shadowing recipe is visible in the listing and the detail output.
- **Q2 — upstream catalog scope**: answered in chat. Ship a curated subset, dropping upstream files that mutate the database, depend on site-specific roles (`role_ro`/`role_rw`), depend on Slony or an external FDW server, are version-stale, or duplicate another shipped recipe with different math.
- **Q3 — `audit` migration**: answered in chat. `audit` stays as it is: its four checks are engine-agnostic driver introspection running across sqlite, PostgreSQL and ClickHouse, and rewriting them as per-engine SQL would add twelve SQL files, two unverified engine paths and no user-visible gain. Recipes are the new surface for PostgreSQL-specific checks.
