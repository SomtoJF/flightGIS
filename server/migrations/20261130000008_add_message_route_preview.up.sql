ALTER TABLE messages
    ADD COLUMN start_choices jsonb,
    ADD COLUMN end_choices jsonb,
    ADD COLUMN start_answer jsonb,
    ADD COLUMN end_answer jsonb,
    ADD COLUMN flight_route jsonb,
    ADD COLUMN route_metadata jsonb;
