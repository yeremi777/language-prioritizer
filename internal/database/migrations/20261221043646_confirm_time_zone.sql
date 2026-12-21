-- +goose Up
ALTER TABLE learners ADD COLUMN time_zone_confirmed BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE learners DROP COLUMN time_zone_confirmed;
