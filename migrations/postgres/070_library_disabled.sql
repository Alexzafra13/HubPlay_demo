-- +goose Up
-- Lista de TV desactivada por el admin: no se ve en ninguna parte ni se
-- refresca, pero conserva canales, orden y favoritos. INTEGER en los dos
-- dialectos, como tls_insecure.
ALTER TABLE libraries ADD COLUMN disabled INTEGER NOT NULL DEFAULT 0;
