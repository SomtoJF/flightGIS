BEGIN;

CREATE TABLE airspace_source_records (
    id bigserial PRIMARY KEY,
    id_external uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    deleted_at timestamptz,
    source text NOT NULL,
    feature_id text NOT NULL,
    country text NOT NULL,
    name text NOT NULL,
    kind text NOT NULL,
    properties jsonb NOT NULL,
    geom geometry(Point,4326) NOT NULL,
    UNIQUE (source, feature_id)
);
CREATE INDEX airspace_source_geom_idx ON airspace_source_records USING gist (geom) WHERE deleted_at IS NULL;

CREATE TABLE airspace_keep_out_zones (
    id bigserial PRIMARY KEY,
    id_external uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    deleted_at timestamptz,
    source_record_id bigint NOT NULL UNIQUE REFERENCES airspace_source_records (id),
    vertical_reference text NOT NULL,
    floor_ft double precision NOT NULL,
    ceiling_ft double precision,
    geom geometry(MultiPolygon,4326) NOT NULL
);
CREATE INDEX airspace_zone_geom_idx ON airspace_keep_out_zones USING gist (geom) WHERE deleted_at IS NULL;

CREATE TABLE airspace_dataset_coverage (
    id bigserial PRIMARY KEY,
    id_external uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    deleted_at timestamptz,
    source text NOT NULL,
    country text NOT NULL,
    csv_sha256 text NOT NULL,
    csv_version text NOT NULL,
    csv_retrieved_at timestamptz NOT NULL,
    boundary_sha256 text NOT NULL,
    boundary_version text NOT NULL,
    boundary_retrieved_at timestamptz NOT NULL,
    fresh_until timestamptz NOT NULL,
    record_count integer NOT NULL,
    heliport_count integer NOT NULL,
    closed_count integer NOT NULL,
    zone_count integer NOT NULL,
    geom geometry(MultiPolygon,4326) NOT NULL,
    UNIQUE (source, country)
);
CREATE INDEX airspace_coverage_geom_idx ON airspace_dataset_coverage USING gist (geom) WHERE deleted_at IS NULL;

ALTER TABLE messages ADD COLUMN endpoint_choices jsonb, ADD COLUMN endpoint_answers jsonb;

COMMIT;
