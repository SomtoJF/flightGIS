-- +goose Down
ALTER TABLE airspace_source_records
    DROP CONSTRAINT airspace_source_records_source_country_feature_id_key,
    ADD UNIQUE (source, feature_id);
