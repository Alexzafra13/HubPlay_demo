-- +goose Up
--
-- 060_drop_opensubtitles_provider.sql — OpenSubtitles se quitó del
-- servidor (nadie lo usaba: ni la web ni la app de TV). Se borra su fila
-- para que no salga en el panel de proveedores.
DELETE FROM providers WHERE name = 'opensubtitles';
