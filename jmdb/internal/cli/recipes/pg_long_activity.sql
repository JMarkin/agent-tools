-- name: pg_long_activity
-- engines: postgres
-- description: Sessions inside a transaction for more than five seconds
-- cost: light
-- source: dataegret/pg-utils sql/db_activity9.6.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT

SELECT
    a.pid AS pid,
    a.state AS state,
    date_trunc('second', clock_timestamp() - coalesce(a.xact_start, a.query_start)) AS age,
    left(regexp_replace(a.query, '\s+', ' ', 'g'), 120) AS query
FROM pg_catalog.pg_stat_activity a
WHERE a.pid <> pg_catalog.pg_backend_pid()
  AND a.state IS DISTINCT FROM 'idle'
  AND coalesce(a.xact_start, a.query_start) < clock_timestamp() - interval '5 seconds'
ORDER BY 3 DESC
LIMIT 20;
