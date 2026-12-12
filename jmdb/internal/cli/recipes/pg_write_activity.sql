-- name: pg_write_activity
-- engines: postgres
-- description: Most written tables with their HOT update rate and fillfactor
-- cost: light
-- source: dataegret/pg-utils sql/table_write_activity.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT

SELECT
    c.oid::regclass::text AS table,
    coalesce(t.n_tup_ins, 0) + 2 * coalesce(t.n_tup_upd, 0)
    - coalesce(t.n_tup_hot_upd, 0) + coalesce(t.n_tup_del, 0) AS writes,
    round(coalesce(t.n_tup_hot_upd, 0) * 100.0 / greatest(t.n_tup_upd, 1), 2) AS hot_rate,
    (SELECT o.option_value FROM pg_catalog.pg_options_to_table(c.reloptions) o
     WHERE o.option_name = 'fillfactor') AS fillfactor
FROM pg_catalog.pg_stat_all_tables t
JOIN pg_catalog.pg_class c ON c.oid = t.relid
WHERE coalesce(t.n_tup_ins, 0) + coalesce(t.n_tup_upd, 0) + coalesce(t.n_tup_del, 0) > 0
ORDER BY 2 DESC, 1
LIMIT 20;
