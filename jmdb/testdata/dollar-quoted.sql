CREATE FUNCTION bump() RETURNS int AS $$UPDATE counters SET n = n + 1; SELECT 1;$$ LANGUAGE sql;
CREATE FUNCTION tagged() RETURNS text AS $body$SELECT 'semi; colon';$body$ LANGUAGE sql;
INSERT INTO counters VALUES (1);
