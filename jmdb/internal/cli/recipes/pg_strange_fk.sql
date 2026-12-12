-- name: pg_strange_fk
-- engines: postgres
-- description: Foreign keys whose column types differ from their target column
-- cost: light
-- source: dataegret/pg-utils sql/check_strange_fk.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT

SELECT
    con.conrelid::regclass::text || '.' || child.attname AS child,
    child_type.typname AS child_type,
    con.confrelid::regclass::text || '.' || parent.attname AS parent,
    parent_type.typname AS parent_type
FROM pg_catalog.pg_constraint con
JOIN pg_catalog.pg_attribute child ON child.attrelid = con.conrelid AND child.attnum = con.conkey[1]
JOIN pg_catalog.pg_attribute parent ON parent.attrelid = con.confrelid AND parent.attnum = con.confkey[1]
JOIN pg_catalog.pg_type child_type ON child_type.oid = child.atttypid
JOIN pg_catalog.pg_type parent_type ON parent_type.oid = parent.atttypid
WHERE con.contype = 'f' AND child.atttypid <> parent.atttypid
ORDER BY 1, 3;
