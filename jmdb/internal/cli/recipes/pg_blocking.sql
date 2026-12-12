-- name: pg_blocking
-- engines: postgres
-- description: Sessions waiting on a lock and the sessions blocking them
-- cost: light
-- source: dataegret/pg-utils sql/locktree.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT

SELECT
    w.pid AS blocked_pid,
    bl.pid AS blocking_pid,
    coalesce(w.wait_event_type || '.' || w.wait_event, 'Lock') AS wait,
    left(regexp_replace(w.query, '\s+', ' ', 'g'), 120) AS query
FROM pg_catalog.pg_stat_activity w
JOIN pg_catalog.pg_stat_activity bl ON bl.pid = ANY (pg_catalog.pg_blocking_pids(w.pid))
WHERE w.wait_event_type = 'Lock'
ORDER BY 1, 2
LIMIT 20;
