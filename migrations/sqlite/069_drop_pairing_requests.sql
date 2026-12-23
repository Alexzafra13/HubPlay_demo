-- +goose Up
-- Las peticiones de emparejamiento se quitan: solo quedan los enlaces de
-- invitacion. Con la tabla se van su ajuste y los avisos que dejaron.
DROP TABLE federation_pending_requests;
DELETE FROM app_settings WHERE key = 'federation.accept_pairing_requests';
DELETE FROM notifications WHERE kind LIKE 'federation.pairing_request_%';
