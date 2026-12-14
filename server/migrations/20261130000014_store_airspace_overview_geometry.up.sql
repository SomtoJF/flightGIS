-- +goose Up
ALTER TABLE airspace_keep_out_zones
    ADD COLUMN overview_geom geometry(MultiPolygon,4326)
    GENERATED ALWAYS AS (ST_Multi(ST_Buffer(ST_SimplifyPreserveTopology(geom, 0.001), 0))) STORED;
