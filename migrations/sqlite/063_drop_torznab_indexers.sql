-- +goose Up
--
-- 063_drop_torznab_indexers.sql - Prowlarr/Torznab was removed (streams
-- now come from Stremio add-ons). The saved indexer list held API keys:
-- delete it instead of leaving it orphaned.
DELETE FROM app_settings WHERE key = 'torznab.indexers';
