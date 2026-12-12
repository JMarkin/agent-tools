-- name: pg_index_progress
-- engines: postgres
-- description: Index builds running right now and the phase each one reached
-- min_version: 120000
-- cost: light
-- source: dataegret/pg-utils sql/indexing_progress.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT

SELECT
    p.pid AS pid,
    p.index_relid::regclass::text AS index,
    p.phase AS phase,
    CASE WHEN p.blocks_total > 0 THEN round(p.blocks_done * 100.0 / p.blocks_total, 1) END AS progress
FROM pg_catalog.pg_stat_progress_create_index p
ORDER BY 1;
