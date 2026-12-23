-- Synthetic prerequisites only for a DISPOSABLE offline PostgreSQL lab
-- after migrations/001_init.sql. Never run against an existing database.
BEGIN;
DO $$ BEGIN
 IF current_database() <> 'release_lab' OR EXISTS (SELECT FROM groups) OR EXISTS (SELECT FROM accounts)
 THEN RAISE EXCEPTION 'requires an empty isolated release_lab'; END IF;
END $$;
INSERT INTO groups(id,name)
 SELECT n,'fixture-'||n FROM unnest(ARRAY[3,23,25,28,29,36,72,81]) n;
-- Seed an existing standard group so 236 cannot pre-populate four legacy
-- plans alongside the forty catalog entries expected by 243.
INSERT INTO groups(id,name) VALUES(82,'GPT 订阅');
SELECT setval('groups_id_seq',100);
INSERT INTO accounts(name,platform,type,status) VALUES('fixture','openai','apikey','disabled');
INSERT INTO account_groups(account_id,group_id)
 SELECT a.id,g.id FROM accounts a CROSS JOIN groups g WHERE a.name='fixture';
COMMIT;
