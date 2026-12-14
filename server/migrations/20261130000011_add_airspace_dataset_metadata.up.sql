-- +goose Up
ALTER TABLE airspace_dataset_coverage
    ADD COLUMN dataset_type text NOT NULL DEFAULT '',
    ADD COLUMN publisher text NOT NULL DEFAULT '',
    ADD COLUMN attribution text NOT NULL DEFAULT '',
    ADD COLUMN boundary_attribution text NOT NULL DEFAULT '',
    ADD COLUMN effective_at timestamptz,
    ADD COLUMN verified_restriction_coverage boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT airspace_verified_restriction_type CHECK (
        NOT verified_restriction_coverage OR dataset_type = 'published_restrictions'
    );
