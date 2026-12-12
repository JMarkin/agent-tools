-- name: pg_replication
-- engines: postgres
-- description: Streaming standbys and the WAL bytes they have not replayed yet
-- cost: light
-- source: dataegret/pg-utils sql/replication_pretty.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT

SELECT
    coalesce(r.client_addr::text, 'local') AS client,
    r.state AS state,
    pg_catalog.pg_wal_lsn_diff(
        CASE WHEN pg_catalog.pg_is_in_recovery()
             THEN pg_catalog.pg_last_wal_replay_lsn()
             ELSE pg_catalog.pg_current_wal_lsn()
        END, r.replay_lsn)::bigint AS lag_bytes
FROM pg_catalog.pg_stat_replication r
ORDER BY 3 DESC NULLS LAST;
