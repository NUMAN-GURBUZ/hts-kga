\set ON_ERROR_STOP 1
DO $$ BEGIN IF current_database() <> 'hts_kga_test' THEN RAISE EXCEPTION 'DURDU'; END IF; END $$;
BEGIN;
DELETE FROM audit_log WHERE run_id = 'd381c547-3299-4105-a25a-1d5c7dd85462';
DELETE FROM cells WHERE run_id = 'd381c547-3299-4105-a25a-1d5c7dd85462';
DELETE FROM estimates WHERE run_id = 'd381c547-3299-4105-a25a-1d5c7dd85462';
DELETE FROM ground_truth WHERE run_id = 'd381c547-3299-4105-a25a-1d5c7dd85462';
DELETE FROM hts_records WHERE run_id = 'd381c547-3299-4105-a25a-1d5c7dd85462';
DELETE FROM integrity_findings WHERE run_id = 'd381c547-3299-4105-a25a-1d5c7dd85462';
DELETE FROM integrity_metrics WHERE run_id = 'd381c547-3299-4105-a25a-1d5c7dd85462';
DELETE FROM metrics WHERE run_id = 'd381c547-3299-4105-a25a-1d5c7dd85462';
DELETE FROM run_config WHERE run_id = 'd381c547-3299-4105-a25a-1d5c7dd85462';
COMMIT;
