-- name: pg_redundant_indexes
-- engines: postgres
-- description: Indexes whose columns are already covered by another index
-- cost: light
-- source: dataegret/pg-utils sql/redundant_indexes.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT

WITH index_data (indexrelid, indrelid, indisunique, nkeys, inddef, key_array) AS (
    SELECT i.indexrelid,
           i.indrelid,
           i.indisunique,
           array_length(string_to_array(i.indkey::text, ' '), 1),
           coalesce(pg_catalog.pg_get_expr(i.indpred, i.indrelid), '')
               || ' ' || coalesce(pg_catalog.pg_get_expr(i.indexprs, i.indrelid), ''),
           string_to_array(i.indkey::text, ' ')
    FROM pg_catalog.pg_index i
)
SELECT
    i2.indexrelid::regclass::text AS index,
    i1.indexrelid::regclass::text AS covered_by,
    pg_catalog.pg_size_pretty(pg_catalog.pg_relation_size(i2.indexrelid)) AS size
FROM index_data i1
JOIN index_data i2 ON i1.indrelid = i2.indrelid AND i1.indexrelid <> i2.indexrelid
WHERE i1.inddef IS NOT DISTINCT FROM i2.inddef
  AND i1.key_array[1:i2.nkeys] = i2.key_array
  AND (
      (i1.nkeys > i2.nkeys AND NOT i2.indisunique)
      OR (i1.nkeys = i2.nkeys
          AND (i1.indisunique AND i2.indisunique AND i1.indexrelid > i2.indexrelid
               OR NOT i1.indisunique AND NOT i2.indisunique AND i1.indexrelid > i2.indexrelid
               OR i1.indisunique AND NOT i2.indisunique))
  )
ORDER BY pg_catalog.pg_relation_size(i2.indexrelid) DESC, 1, 2
LIMIT 20;
