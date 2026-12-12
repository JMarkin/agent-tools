-- name: pg_low_used_indexes
-- engines: postgres
-- description: Non-unique indexes on heavily written tables that almost never serve a scan
-- cost: light
-- source: dataegret/pg-utils sql/low_used_indexes.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT

WITH table_writes (relid, write_activity) AS (
    SELECT relid,
           coalesce(n_tup_ins, 0) + coalesce(n_tup_upd, 0)
           - coalesce(n_tup_hot_upd, 0) + coalesce(n_tup_del, 0)
    FROM pg_catalog.pg_stat_user_tables
)
SELECT
    s.indexrelid::regclass::text AS index,
    s.idx_scan AS scans,
    w.write_activity AS writes,
    pg_catalog.pg_size_pretty(pg_catalog.pg_relation_size(s.indexrelid)) AS size
FROM pg_catalog.pg_stat_user_indexes s
JOIN pg_catalog.pg_index i ON i.indexrelid = s.indexrelid
JOIN table_writes w ON w.relid = s.relid
WHERE NOT i.indisunique
  AND s.idx_scan::float / (w.write_activity + 1)::float < 0.01
  AND w.write_activity > CASE WHEN pg_catalog.pg_is_in_recovery() THEN -1 ELSE 10000 END
ORDER BY w.write_activity DESC, 1
LIMIT 20;
