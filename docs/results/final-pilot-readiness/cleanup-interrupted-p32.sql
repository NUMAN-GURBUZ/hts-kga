\set ON_ERROR_STOP 1
DO $$ BEGIN IF current_database() <> 'hts_kga_test' THEN RAISE EXCEPTION 'DURDU'; END IF; END $$;
BEGIN;
DELETE FROM audit_log WHERE run_id = '4e6b7dfb-9770-41db-8262-b4bf25d6ba48';
DELETE FROM cells WHERE run_id = '4e6b7dfb-9770-41db-8262-b4bf25d6ba48';
DELETE FROM estimates WHERE run_id = '4e6b7dfb-9770-41db-8262-b4bf25d6ba48';
DELETE FROM ground_truth WHERE run_id = '4e6b7dfb-9770-41db-8262-b4bf25d6ba48';
DELETE FROM hts_records WHERE run_id = '4e6b7dfb-9770-41db-8262-b4bf25d6ba48';
DELETE FROM integrity_findings WHERE run_id = '4e6b7dfb-9770-41db-8262-b4bf25d6ba48';
DELETE FROM integrity_metrics WHERE run_id = '4e6b7dfb-9770-41db-8262-b4bf25d6ba48';
DELETE FROM metrics WHERE run_id = '4e6b7dfb-9770-41db-8262-b4bf25d6ba48';
DELETE FROM run_config WHERE run_id = '4e6b7dfb-9770-41db-8262-b4bf25d6ba48';
COMMIT;
