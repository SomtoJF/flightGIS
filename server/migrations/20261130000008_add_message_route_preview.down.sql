ALTER TABLE messages
    DROP COLUMN start_choices,
    DROP COLUMN end_choices,
    DROP COLUMN start_answer,
    DROP COLUMN end_answer,
    DROP COLUMN flight_route,
    DROP COLUMN route_metadata;
