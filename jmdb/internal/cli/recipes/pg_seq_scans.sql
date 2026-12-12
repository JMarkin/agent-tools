-- name: pg_seq_scans
-- engines: postgres
-- description: Tables read by sequential scans that walked over many rows
-- cost: light
-- source: dataegret/pg-utils sql/seq_scan_tables.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT

SELECT
    t.schemaname || '.' || t.relname AS table,
    t.seq_scan AS seq_scans,
    t.seq_tup_read AS rows_read
FROM pg_catalog.pg_stat_all_tables t
WHERE t.seq_scan > 0
  AND t.seq_tup_read > 100000
  AND t.schemaname <> 'pg_catalog'
ORDER BY t.seq_tup_read DESC, 1
LIMIT 20;
