-- +goose Up
ALTER TABLE messages ADD COLUMN suggestions jsonb;
