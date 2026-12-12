-- name: pg_statements
-- engines: postgres
-- description: Statements ranked by total execution time in this database
-- min_version: 130000
-- requires: pg_stat_statements
-- cost: medium
-- source: dataegret/pg-utils sql/query_stat_time.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT

SELECT
    left(s.query, 200) AS query,
    sum(s.calls) AS calls,
    round(sum(s.total_exec_time)::numeric, 2) AS total_ms,
    round(sum(s.total_exec_time)::numeric / greatest(sum(s.calls), 1), 2) AS avg_ms
FROM pg_stat_statements s
WHERE s.dbid = (SELECT d.oid FROM pg_catalog.pg_database d WHERE d.datname = current_database())
GROUP BY s.query
ORDER BY 3 DESC
LIMIT 20;
