-- name: pg_index_bloat
-- engines: postgres
-- description: Btree indexes whose freed space exceeds their live data
-- requires: pgstattuple
-- cost: heavy
-- source: dataegret/pg-utils sql/index_bloat.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT

WITH bloat (indexrelid, waste) AS (
    SELECT i.indexrelid,
           coalesce(
               (SELECT CASE WHEN b.avg_leaf_density = 'NaN' THEN 0
                            ELSE ceil(pg_catalog.pg_relation_size(i.indexrelid)
                                 * (1 - b.avg_leaf_density
                                      / coalesce((SELECT o.option_value
                                                  FROM pg_catalog.pg_options_to_table(c.reloptions) o
                                                  WHERE o.option_name = 'fillfactor')::real, 90)))::bigint
                       END
                  FROM pgstatindex(i.indexrelid::regclass::text) b),
               0)
    FROM pg_catalog.pg_index i
    JOIN pg_catalog.pg_class c ON c.oid = i.indexrelid
    JOIN pg_catalog.pg_class t ON t.oid = i.indrelid
    JOIN pg_catalog.pg_namespace n ON n.oid = t.relnamespace
    WHERE i.indisvalid
      AND c.relpersistence = 'p'
      AND c.relam = (SELECT a.oid FROM pg_catalog.pg_am a WHERE a.amname = 'btree')
      AND n.nspname <> 'information_schema'
      AND n.nspname NOT LIKE 'pg_%'
)
SELECT
    b.indexrelid::regclass::text AS index,
    pg_catalog.pg_size_pretty(pg_catalog.pg_relation_size(b.indexrelid)) AS size,
    pg_catalog.pg_size_pretty(b.waste) AS waste
FROM bloat b
WHERE b.waste > 0
ORDER BY b.waste DESC
LIMIT 100;
