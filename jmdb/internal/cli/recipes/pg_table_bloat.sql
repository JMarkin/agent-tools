-- name: pg_table_bloat
-- engines: postgres
-- description: Tables whose free and dead space exceeds their live tuples
-- requires: pgstattuple
-- cost: heavy
-- source: dataegret/pg-utils sql/table_bloat_approx.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT

WITH bloat (relid, size, waste) AS (
    SELECT c.oid,
           pg_catalog.pg_relation_size(c.oid)
               + coalesce(pg_catalog.pg_relation_size(c.reltoastrelid), 0),
           pg_catalog.pg_relation_size(c.oid)
               * coalesce((SELECT o.option_value
                           FROM pg_catalog.pg_options_to_table(c.reloptions) o
                           WHERE o.option_name = 'fillfactor')::numeric, 100) / 100
               + coalesce(pg_catalog.pg_relation_size(c.reltoastrelid), 0)
               - (SELECT a.approx_tuple_len FROM pgstattuple_approx(c.oid) a)
               - coalesce((SELECT CASE WHEN c.reltoastrelid = 0 THEN 0
                                       ELSE (SELECT a.approx_tuple_len
                                             FROM pgstattuple_approx(c.reltoastrelid) a)
                                  END), 0)
    FROM pg_catalog.pg_class c
    JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
    WHERE c.relkind IN ('r', 'm')
      AND n.nspname <> 'information_schema'
      AND n.nspname NOT LIKE 'pg_%'
      AND (c.relpersistence = 'p' OR NOT pg_catalog.pg_is_in_recovery())
)
SELECT
    b.relid::regclass::text AS table,
    pg_catalog.pg_size_pretty(b.size) AS size,
    pg_catalog.pg_size_pretty(b.waste) AS waste
FROM bloat b
WHERE b.waste > 0
ORDER BY b.waste DESC
LIMIT 20;
