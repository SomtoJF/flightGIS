BEGIN;
ALTER TABLE messages DROP COLUMN endpoint_choices, DROP COLUMN endpoint_answers;
DROP TABLE airspace_dataset_coverage, airspace_keep_out_zones, airspace_source_records;
COMMIT;
