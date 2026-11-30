# Estado del proyecto

> **Leer al empezar cada sesión. Actualizar al cerrarla** (estado,
> pendientes y "Próxima sesión"). Solo lo vivo: lo terminado se borra de
> aquí (queda en el git log). Máximo ~150 líneas.

Última actualización: **2026-11-30**.

## Cómo retomar

1. Leer este fichero; si toca decidir qué construir, `docs/ROADMAP.md`.
2. `git fetch origin main && git log --oneline -15 origin/main`: si hay
   commits que no se reflejan aquí, apuntarlos antes de nada.
3. CI de `main` (GitHub Actions) y PRs abiertos.
4. Verificar que todo está verde **antes** de tocar nada:
   - `go build ./... && go vet ./... && go test ./...`
   - `cd web && CI=true pnpm install --frozen-lockfile && pnpm exec tsc -b && pnpm test --run && pnpm exec knip && pnpm exec eslint .`
   - `golangci-lint run ./...` (v2.15.0; sin binario:
     `go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...`)
5. Elegir la siguiente tarea de "Próxima sesión".

## Estado

MVP funcional, cerca de early-production. `main` con CI verde (último
fallo conocido, E2E, arreglado el 2026-11-26). Go 1.26.11. Backend: 45
paquetes con tests verdes en SQLite (CI también con Postgres 16).
Frontend: ~783 tests vitest, `knip`/`tsc` limpios. Producción (servidor de
la TV, `192.168.1.100:8097`) **sin desplegar** desde antes del
2026-11-26: le falta todo lo de las últimas sesiones.

## Revisión completa del proyecto (en curso, desde 2026-11-30)

Revisión por bloques buscando fallos reales y mejoras. Cada bloque: leer
el código, arreglar lo verificado con test que falle sin el arreglo,
apuntar aquí solo lo que quede (el detalle de lo arreglado está en los
commits). Bloques:

| # | Bloque | Estado |
|---|---|---|
| 1 | `auth`, `user`, middleware HTTP (`internal/api`) | ✅ 2026-11-30: 6 fallos (sesiones al cambiar clave, `sid` en el token, usuarios borrados/degradados, enumeración en login, emparejado TV, lockout) |
| 2 | `stream`, `probe` + handlers de streaming | ✅ 2026-11-30: pausa larga rompía la reproducción, bucle de reinicios con HW lento (PB-19) y salto lejano sin espera fija, PB-26, PB-39 |
| 3 | `library`, `scanner`, `provider`, `imaging` | ✅ 2026-11-30: carpeta desmontada vaciaba la biblioteca, watcher muerto si la carpeta aparecía tarde o se recreaba, escaneos del watcher descartados durante otro escaneo, API key de TMDb/Fanart en los logs, imágenes truncadas o HTML guardado como póster. Sin leer a fondo: detector de intros (`segment_*`, `fingerprint.go`) e `imagerefresh.go` |
| 4 | `iptv` | ✅ 2026-11-30: DNS rebinding + DNS síncrono por segmento en el proxy (PB-29/30), passthrough colgado sin vigilante (PB-31), usuario/clave de las listas Xtream en los logs, tests de `rewriteHLSPlaylist`/`resolveURL`. Sin leer a fondo: `transmux.go` (1.250 líneas) |
| 5 | `federation` | ✅ 2026-11-30: 429 a mitad de película (F-5), pausa larga rompía el stream del amigo (sesión de 5 min + ffmpeg reapeado), invitación de un solo uso emparejaba a varios (F-9). F-6 y F-8 cerrados por análisis (el reaper de stream ya para el ffmpeg; Continuar viendo ya filtra peers no emparejados) |
| 6 | `torrentstream`, `upload` | ⏳ siguiente |
| 7 | `db`, `config`, `cmd/hubplay` (cableado) | ⏳ |
| 8 | Frontend (`web/`) | ⏳ |

Al revisar cada bloque, recortar su doc de `docs/reference/` si lo tiene
(`federation.md` aún describe la rotación de claves como si existiera).

**Después de los bloques: pasada de claridad** (pedida por el usuario:
código más claro, más corto, mejor organizado; sin cambiar
comportamiento). Candidatos vistos hasta ahora:
- `handlers/media/stream.go`: el parseo de `?audio=`/`?subtitle=` está
  copiado 4 veces; el comentario de `DisableWriteDeadline`, 7.
- `stream.Manager.TouchSession` no lo llama nadie.
- `federation` tiene su propia copia de `waitForFile`.
- Los tests de TMDb/Fanart no prueban el `get()` real (la URL base es
  una constante y reescriben la petición a mano): hacerla un campo.
- `auth.Service`: fachada con 4 sub-servicios embebidos y campos
  duplicados para esquivar la ambigüedad del embedding; probablemente
  sobra.
- Comentarios largos en inglés en handlers (la regla es cortos y en
  español).

**Bloque 2 — visto y sin arreglar:**
- Los topes de sesiones de transcode se comprueban y luego se arranca
  sin reservar el hueco: dos usuarios a la vez pueden pasarse del tope
  en uno. No observado.
- `ManagedSession.Session` lo cambia el reinicio bajo `m.mu`, pero el
  handler lo lee sin lock (`OutputDir`, `SegmentPlan`): carrera de datos
  teórica (el puntero es atómico en la práctica).
- Federación: el transcode federado sirve el manifest progresivo de
  ffmpeg (el amigo no puede saltar más allá de lo codificado).

**Bloque 3 — visto y sin arreglar:**
- Comportamiento nuevo a sabiendas: si una carpeta de biblioteca se vacía
  del todo, sus items NO pasan a "no disponible" (no se distingue de un
  NAS desmontado; Jellyfin hace lo mismo). Borrar a mano desde el admin.
- `enrichIfMissing` vuelve a consultar TMDb en cada escaneo por cada item
  sin imágenes (sin coincidencia, episodios sin still); lo amortigua la
  caché HTTP en memoria de 7 días, pero se pierde al reiniciar.

**Bloque 1 — visto y sin arreglar (decisiones del usuario o menores):**
- Un perfil hijo sin PIN puede cambiar al perfil titular (admin) si el
  titular no tiene PIN: es el modelo "¿Quién está viendo?" de Netflix,
  pero conviene avisar en la UI de poner PIN al perfil admin.
- `EnforcePasswordChange` y `ValidateToken` leen el usuario de BD dos
  veces por request mutante: se podría pasar el usuario por contexto.
- El access token sigue vivo hasta 15 min tras cerrar sesión o cambiar la
  clave (JWT sin estado; se podría comprobar el `sid` contra BD).

## Próxima sesión (en orden)

1. **Desplegar `main` en el servidor de la TV** (`docker compose pull &&
   docker compose up -d`; arranca con la migración 059 y copia previa de
   la BD) y probar: orden estándar de canales que sobrevive a "Actualizar
   canales", admin en el móvil, invitar a un servidor amigo, QR de
   emparejado, saltos en la tele, series de amigos. Guías:
   `docs/operations/panel-admin.md`, `docs/operations/servidores-amigos.md`
   y el `project-status.md` de la app (§0).
2. Lo que salga de probar en la TV, primero.
3. Seguir la revisión: **bloque 6 (`torrentstream`, `upload`)**.
4. Pilar 2: indexar keyframes en segundo plano tras el escaneo.

## Pendientes abiertos

Heredados de los audits de 2026 (ya borrados; el detalle está en el git
log de `docs/memory/`). **Sin verificar desde junio–septiembre**: se
confirman al revisar su bloque.

**Reproducción / IPTV (bloques 2 y 4)**
- B2: los guardas SSRF de `imaging` (descarga de imágenes) siguen
  resolviendo y luego conectando (DNS rebinding). En el proxy IPTV ya se
  valida en el `Control` del dialer; en `imaging` el cliente respeta
  `HTTP(S)_PROXY` y ahí el `Control` vería la IP del proxy: decidir antes.
  El transmux no puede (conecta ffmpeg): solo comprobación previa.
- PB-33 (web): atajos de teclado del reproductor activos con modales.
- Tests que faltan: integración ffmpeg real en `stream/transcode`;
  restart por seek / 429 /
  Stop↔Restart con `-race`; trickplay TryLock.
- IPTV: un upstream finito que ffmpeg procesa entero antes del primer
  segmento acaba en 502.

**Federación (bloque 5)**
- F-7: los fallos de auth entre servidores no se auditan ni emiten
  `EventPeerKeyMismatch` (solo log Warn).
- F-8 (resto): revocar un amigo deja filas huérfanas (shares, caché,
  progreso); ya no se ven, solo ocupan.
- F-11: `advertised_url` se fía de `X-Forwarded-Host`.
- F-12: `aud` multivaluado aceptado. F-13: goroutines de pairing sin
  drenar al apagar.
- "Seguir viendo de tus amigos" no muestra episodios (la caché solo
  guarda items raíz).

**Torrent (bloque 6):** tests de handler `Play`/`HLSPlaylist`/`HLSSegment`;
refcount explícito del torrent desde el VOD (T-6).

**Config/operación (bloque 7)**
- M23: overrides de env no parseables se ignoran en silencio; no se
  validan CIDRs de `trusted_proxies`, `bind`, `base_url`.
- M24: `hubplay.example.yaml` incompleto (`rate_limit`, `iptv.transmux`).
- M21: sin alertas más allá de logs (documentar journald/Loki).
- M6: sin copia de seguridad periódica en `deploy/`.
- B6: `/health` sin auth devuelve el texto crudo del error de BD.
- `POST /setup/libraries` no usa snake_case; `/health` sin `/api/v1`
  devuelve la SPA.

**Frontend (bloque 8):** ESLint sin reglas type-aware
(`no-floating-promises`); páginas grandes sin tests; fase 2 del rediseño
del admin (Usuarios, Servidores amigos, Estado, cabeceras de Auditoría,
Claves, Copia, BD, CORS, Logs); la web no usa aún los hijos de series de
amigos.

**Otros**
- Dependabot: cerrar los PR ya cubiertos (#547, #543, #542, #511, #532);
  decidir react-router 8; probar y mergear los menores uno a uno.
- Gobernanza: `SECURITY.md`, `CODEOWNERS`.
- Retirar `/subtitles/external*` + proveedor OpenSubtitles (sin uso).

**Acciones de operador (no código):** desplegar en el servidor de la TV;
fijar `NSSM_EXPECTED_SHA256` tras la próxima release; SignPath para firmar
el instalador Windows (`docs/reference/windows-installer-signing.md`);
probar ese instalador.
