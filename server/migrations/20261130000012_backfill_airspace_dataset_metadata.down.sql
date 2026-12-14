-- +goose Down
UPDATE airspace_dataset_coverage SET dataset_type = '', publisher = '', attribution = '',
    boundary_attribution = '', effective_at = NULL, verified_restriction_coverage = false
WHERE source IN ('OurAirports', 'NATS AIS', 'NATS AIS · ENR 5.4 Area 1');
