-- +goose Up
-- joint = 1: position cuenta entre los canales de todas las listas de TV y
-- no solo entre los de la suya.
ALTER TABLE user_channel_order ADD COLUMN joint INTEGER NOT NULL DEFAULT 0;
ALTER TABLE library_channel_order ADD COLUMN joint INTEGER NOT NULL DEFAULT 0;
