-- +goose Up
UPDATE airspace_dataset_coverage SET
    dataset_type = CASE source
        WHEN 'OurAirports' THEN 'airport_inventory'
        WHEN 'NATS AIS' THEN 'published_restrictions'
        ELSE 'obstacles'
    END,
    publisher = CASE WHEN source LIKE 'NATS AIS%' THEN 'NATS AIS' ELSE source END,
    attribution = CASE WHEN source = 'NATS AIS' THEN 'NATS ENR 5.1' ELSE source END,
    boundary_attribution = CASE
        WHEN country = 'NG' THEN 'geoBoundaries · GRID3 · CC BY 4.0'
        WHEN country = 'GB' THEN 'geoBoundaries · Eurostat · CC BY 4.0'
        ELSE boundary_version
    END,
    effective_at = CASE WHEN csv_version ~ '^AIXM [0-9]{4}-[0-9]{2}-[0-9]{2}$'
        THEN (substring(csv_version from 6)::date::timestamp AT TIME ZONE 'UTC') END,
    verified_restriction_coverage = source = 'NATS AIS'
WHERE source IN ('OurAirports', 'NATS AIS', 'NATS AIS · ENR 5.4 Area 1');
