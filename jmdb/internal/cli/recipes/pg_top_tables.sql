-- name: pg_top_tables
-- engines: postgres
-- description: Largest tables including their indexes and toast storage
-- cost: light
-- source: dataegret/pg-utils sql/top_tables.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT

SELECT
    c.oid::regclass::text AS table,
    pg_catalog.pg_size_pretty(pg_catalog.pg_total_relation_size(c.oid)) AS size
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'm')
  AND n.nspname <> 'information_schema'
  AND n.nspname NOT LIKE 'pg_%'
ORDER BY pg_catalog.pg_total_relation_size(c.oid) DESC, 1
LIMIT 20;
