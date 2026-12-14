-- +goose Up
ALTER TABLE airspace_source_records
    DROP CONSTRAINT airspace_source_records_source_feature_id_key,
    ADD UNIQUE (source, country, feature_id);
