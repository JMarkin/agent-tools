-- SC-001 benchmark fixture for `jmdb audit` (PostgreSQL).
--
-- Requires an explicit FRESH database: this script only creates, it never
-- drops, so running it twice fails on existing tables. Create the database
-- yourself first:
--   createdb jmdb_bench
--   psql -v ON_ERROR_STOP=1 -d jmdb_bench -f testdata/bench/audit.sql
--
-- Shape: 32 tables x 100000 rows. Every table has a primary key. t01..t24
-- carry exactly one user index; t25..t32 carry none. ref_id and parent_id are
-- fk-ish and NULLable, but no foreign key is declared. Deterministic: no
-- random(), every value derives from the row number. Ends with ANALYZE.

\set ON_ERROR_STOP on

DO $$
DECLARE
  name text;
  i integer;
BEGIN
  FOR i IN 1..32 LOOP
    name := 't' || lpad(i::text, 2, '0');

    EXECUTE format($f$
      CREATE TABLE %1$I (
        id integer PRIMARY KEY,
        grp integer NOT NULL,
        name text NOT NULL,
        amount numeric(10,2) NOT NULL,
        created_at timestamptz NOT NULL,
        ref_id integer,
        parent_id integer
      )
    $f$, name);

    -- Percent signs doubled: format() consumes %s/%I style placeholders.
    EXECUTE format($f$
      INSERT INTO %1$I (id, grp, name, amount, created_at, ref_id, parent_id)
      SELECT g,
             g %% 97,
             'name-' || g,
             (g %% 10000) / 100.0,
             timestamptz '2024-01-01 00:00:00+00' + (g %% 86400) * interval '1 second',
             CASE WHEN g %% 7 = 0 THEN NULL ELSE g END,
             CASE WHEN g %% 11 = 0 THEN NULL ELSE g %% 100000 + 1 END
      FROM generate_series(1, 100000) AS g
    $f$, name);

    IF i <= 24 THEN
      EXECUTE format('CREATE INDEX %I ON %I (grp)', 'idx_' || name || '_grp', name);
    END IF;
  END LOOP;
END $$;

ANALYZE;

-- Fixture self-check: the benchmark relies on the exact 32 / 24 split.
DO $$
DECLARE
  table_count integer;
  index_count integer;
BEGIN
  SELECT count(*) INTO table_count
  FROM pg_class c
  JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname = current_schema()
    AND c.relkind = 'r'
    AND c.relname ~ '^t[0-9]{2}$';

  SELECT count(*) INTO index_count
  FROM pg_class c
  JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname = current_schema()
    AND c.relkind = 'i'
    AND c.relname ~ '^idx_t[0-9]{2}_grp$';

  IF table_count <> 32 OR index_count <> 24 THEN
    RAISE EXCEPTION 'benchmark fixture mismatch: % tables, % user indexes (want 32/24)',
      table_count, index_count;
  END IF;
END $$;
