-- +goose Down
ALTER TABLE airspace_keep_out_zones DROP COLUMN overview_geom;
