# Seguridad

## Versiones con soporte

Solo la última release (y `nightly`, que sigue a `main`). Los arreglos de
seguridad no se portan a versiones anteriores: actualiza.

## Cómo avisar de una vulnerabilidad

No abras un issue público. Usa **Security → Report a vulnerability** en
el repositorio de GitHub (aviso privado). Incluye la versión, cómo
reproducirlo y el impacto que ves.

Respuesta orientativa: acuse en una semana y arreglo según gravedad. Es
un proyecto personal, sin plazos garantizados.

## Alcance

El servidor (Go), la web embebida y los instaladores. HubPlay está
pensado para la red de casa: si lo expones a Internet, ponlo detrás de
un proxy con HTTPS y protege `/metrics` (ver `hubplay.example.yaml`).
