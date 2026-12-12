-- name: pg_indexes_with_nulls
-- engines: postgres
-- description: Indexes over columns whose values are mostly null
-- cost: light
-- source: dataegret/pg-utils sql/indexes_with_nulls.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT

SELECT
    i.indexrelid::regclass::text AS index,
    a.attname AS column,
    st.stanullfrac AS null_frac
FROM pg_catalog.pg_index i
JOIN pg_catalog.pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY (i.indkey)
JOIN pg_catalog.pg_statistic st ON st.starelid = i.indrelid AND st.staattnum = a.attnum
WHERE st.stanullfrac > 0.5
  AND pg_catalog.pg_relation_size(i.indexrelid) > 10 * 8192
ORDER BY pg_catalog.pg_relation_size(i.indexrelid) DESC, 1, 2
LIMIT 20;
