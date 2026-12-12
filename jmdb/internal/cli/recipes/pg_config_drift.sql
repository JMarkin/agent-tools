-- name: pg_config_drift
-- engines: postgres
-- description: Settings that differ from their default or wait for a restart
-- cost: light
-- source: dataegret/pg-utils sql/check_config.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT

SELECT
    s.name AS name,
    CASE WHEN s.unit IN ('8kB', 'kB') AND s.setting <> '-1'
         THEN pg_catalog.pg_size_pretty(s.setting::bigint * CASE s.unit WHEN '8kB' THEN 8192 ELSE 1024 END)
         ELSE s.setting
    END AS setting,
    s.source AS source,
    s.pending_restart AS pending_restart
FROM pg_catalog.pg_settings s
WHERE (s.sourcefile IS NOT NULL
    OR s.pending_restart
    OR s.setting <> s.boot_val
    OR s.reset_val <> s.boot_val
    OR s.source NOT IN ('default', 'override'))
  AND (s.name, s.setting) NOT IN (
      ('log_filename', 'postgresql-%Y-%m-%d_%H%M%S.log'),
      ('log_checkpoints', 'on'),
      ('logging_collector', 'on'),
      ('log_replication_commands', 'on'),
      ('log_destination', 'stderr'),
      ('transaction_read_only', 'on'),
      ('transaction_read_only', 'off'),
      ('application_name', 'psql'),
      ('archive_command', '(disabled)'))
ORDER BY 1;
