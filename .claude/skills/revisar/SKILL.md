---
name: revisar
description: Revisa una función de HubPlay de punta a punta (Go, SQL, ffmpeg y web) y la deja más rápida y con menos código, midiendo antes y después. Funciones - canales, reproduccion, biblioteca, portada, online, hubtv, usuarios, federacion, admin.
argument-hint: "[función]"
---

# Revisar una función

Función pedida: `$ARGUMENTS`. A diferencia de `/auditar`, que solo mide, aquí
se arregla. Una función por PR.

## Para qué equipo se optimiza

- Un servidor modesto: **2 a 4 núcleos, sin gráfica**, disco lento. Una mejora
  que solo se nota con gráfica va al final.
- Orden: no convertir > convertir una vez para todos > convertir más barato.
- El servidor de verdad tiene decenas de miles de canales con guía y ficheros
  de todo tipo. Lo que hay en el PC de desarrollo no lo representa: fabricar
  la muestra y no dar por bueno nada medido con cuatro ficheros H.264.

## Vuelta

1. Leer `docs/STATUS.md` y `docs/CONVENTIONS.md`.
2. Medir y guardar: `medir.py --json antes.json`.
3. Quitar lo muerto y lo repetido; luego, lo que salga arriba en el perfil.
4. Medir otra vez con `--antes antes.json`. Si no mejora, se deshace.
5. Test que falle sin el arreglo; todas las comprobaciones de `CLAUDE.md`.
6. Actualizar `STATUS.md` y abrir el PR. No se mezcla sin el usuario.

## Medir

- **API y base de datos:** `python .claude/skills/revisar/medir.py`. Servidor
  aparte, 5.000 películas y 20.000 canales con guía. Sembrar tarda más de un
  minuto: con `--base fichero.db` se reutiliza. En Git Bash, antes de pasar
  rutas, `export MSYS_NO_PATHCONV=1`.
- **Saltos:** `PYTHONUTF8=1 python scripts/seek-check.py <binario>`.
- **ffmpeg:** `ffmpeg -benchmark` limitado a 2 hilos (`taskset` en Linux,
  afinidad en Windows) y con 4K HEVC HDR, HEVC de 10 bits, 1080i y AVI.
- **Código muerto:** `deadcode ./...` y `pnpm exec knip`. Lo que solo usan los
  tests también sobra.
- **En Windows** se saltan los tests con ffprobe falso y no hay `-race`:
  pasar `internal/stream`, `iptv` y `torrentstream` en un contenedor de Go.

Nunca contra `config/`, el puerto 8096 ni los contenedores del usuario.

## Ya medido, no repetir

- Filtros de conversión: `fast_bilinear`, quitar `bwdif` y `skip_loop_filter`
  no ahorran nada apreciable a 2 hilos.
- Listas de la biblioteca: los índices ya son los buenos.
- Permiso en cada petición: 45 µs. Guardarlo en memoria no compensa.

## Objetivos

Arranque < 3 s, saltos < 2 s, portada < 50 ms por fila con 20.000 canales.

## Dónde está cada cosa

| Función | Go | Web |
|---|---|---|
| canales | `internal/iptv`, `handlers/iptv` | `components/livetv` |
| reproduccion | `internal/stream`, `handlers/media` | `components/player` |
| biblioteca | `internal/library`, `probe`, `imaging` | `pages/ItemDetail` |
| portada | `internal/db/home*.go`, `handlers/me` | `components/home` |
| online | `internal/torrentstream`, `addons`, `handlers/online` | `pages/OnlineDetail`, `components/online` |
| usuarios | `internal/auth`, `internal/user` | `pages/Settings`, `components/profiles` |
| federacion | `internal/federation` | `pages/PeersPage` |
| hubtv | `internal/hubtv` | `components/hubtv` |
| admin | `internal/api/mount_admin*.go`, `handlers/admin` | `pages/admin`, `components/admin` |
