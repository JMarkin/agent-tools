-- name: pg_partial_index_candidates
-- engines: postgres
-- description: Single-column indexes where a partial index on the top values would do
-- cost: light
-- source: dataegret/pg-utils sql/index_candidates_to_partial.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT

SELECT
    i.indrelid::regclass::text AS table,
    a.attname AS column,
    coalesce(t.n_live_tup, 0) AS rows
FROM pg_catalog.pg_index i
JOIN pg_catalog.pg_class c ON c.oid = i.indrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
JOIN pg_catalog.pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = i.indkey[0]
JOIN pg_catalog.pg_stats s ON s.schemaname = n.nspname AND s.tablename = c.relname AND s.attname = a.attname
LEFT JOIN pg_catalog.pg_stat_user_tables t ON t.relid = i.indrelid
WHERE i.indnatts = 1
  AND pg_catalog.pg_relation_size(i.indexrelid) > 10 * 8192
  AND (SELECT sum(f) FROM unnest(s.most_common_freqs[1:5]) f) >= 0.95
ORDER BY pg_catalog.pg_relation_size(i.indexrelid) DESC, 1, 2
LIMIT 20;
