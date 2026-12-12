-- name: pg_vacuum_progress
-- engines: postgres
-- description: Vacuums running right now and how much of the heap they scanned
-- min_version: 90600
-- cost: light
-- source: dataegret/pg-utils sql/vacuum_progress.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT

SELECT
    p.pid AS pid,
    p.relid::regclass::text AS table,
    p.phase AS phase,
    round(p.heap_blks_scanned * 100.0 / nullif(p.heap_blks_total, 0), 1) AS progress
FROM pg_catalog.pg_stat_progress_vacuum p
ORDER BY 1;
