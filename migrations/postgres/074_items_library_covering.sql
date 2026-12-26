-- +goose Up
-- Contar y pesar una biblioteca leia todas sus filas (is_available y size no
-- estaban en el indice). El de antes ya lo cubre idx_items_library_parent_type.
DROP INDEX IF EXISTS idx_items_library;
CREATE INDEX idx_items_library_size ON items(library_id, is_available, size);
