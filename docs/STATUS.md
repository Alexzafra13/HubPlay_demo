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
apuntar aquí lo que quede. Bloques del backend:

| # | Bloque | Estado |
|---|---|---|
| 1 | `auth`, `user`, middleware HTTP (`internal/api`) | ✅ 2026-11-30 (abajo) |
| 2 | `stream` + handlers de streaming | ⏳ siguiente |
| 3 | `library`, `scanner`, `provider`, `imaging` | ⏳ |
| 4 | `iptv` | ⏳ |
| 5 | `federation` | ⏳ |
| 6 | `torrentstream`, `upload` | ⏳ |
| 7 | `db`, `config`, `cmd/hubplay` (cableado) | ⏳ |
| 8 | Frontend (`web/`) | ⏳ |

Al revisar cada bloque, recortar su doc de `docs/reference/` si lo tiene
(`federation.md` aún describe la rotación de claves como si existiera).

**Bloque 1 — arreglado (2026-11-30):**
- Cambiar la clave desde "Mi cuenta" no cerraba las demás sesiones: una
  sesión robada seguía refrescando 30 días. Ahora se cierran todas menos
  la del que llama.
- El access token lleva `sid` (id de sesión). Con eso la web marca por fin
  "Este dispositivo" en `/me/sessions` (la cookie de refresh, con
  `Path=/api/v1/auth`, nunca llegaba a `/me/*`) y revocar la propia sesión
  borra las cookies.
- El token de un usuario **borrado** seguía valiendo hasta caducar (hasta
  15 min); ahora 401 al momento. El rol se relee de BD: un admin degradado
  deja de serlo en la siguiente request.
- Login: la clave se comprueba antes que el estado de la cuenta (antes se
  podía saber, sin la clave, si una cuenta estaba desactivada/caducada) y
  un usuario inexistente cuesta lo mismo (bcrypt de relleno).
- Emparejado de TV: el código se consume con un UPDATE condicional
  **antes** de emitir la sesión (dos polls simultáneos ya no dan dos
  sesiones).
- Rate-limit de login: con `login_lockout` > `login_window` el bloqueo
  duraba menos de lo configurado.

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
3. Seguir la revisión: **bloque 2 (`stream`)**.
4. Pilar 2: indexar keyframes tras el escaneo + reinicio inmediato del
   transcode en saltos lejanos (`handlers/media/stream.go`, `waitForFile`
   de 2 s).
5. Federación F-5/F-6 (ver pendientes).

## Pendientes abiertos

Heredados de los audits de 2026 (ya borrados; el detalle está en el git
log de `docs/memory/`). **Sin verificar desde junio–septiembre**: se
confirman al revisar su bloque.

**Reproducción (bloque 2)**
- PB-19: con hardware lento el handler reinicia ffmpeg tras 2 s y pierde
  lo hecho; si lo pedido está pocos segmentos por delante, esperar.
- PB-26: duración "N/A" en ffprobe → 0; usar la mayor de los streams.
- PB-29/30 (+B2): `net.LookupIP` síncrono por segmento en el proxy IPTV y
  DNS-rebinding en los guardas SSRF; validar la IP en el `Control` del
  `net.Dialer`.
- PB-31: sin watchdog de cuerpo parado en el passthrough TS sin transmux.
- PB-33 (web): atajos de teclado del reproductor activos con modales.
- PB-39: índice de pista de subtítulos fuera de rango → debería ser 400.
- Tests que faltan: integración ffmpeg real en `stream/transcode`;
  `rewriteHLSPlaylist`/`resolveURL` de IPTV; restart por seek / 429 /
  Stop↔Restart con `-race`; trickplay TryLock.
- IPTV: un upstream finito que ffmpeg procesa entero antes del primer
  segmento acaba en 502.

**Federación (bloque 5)**
- F-5: los segmentos HLS cuentan contra el rate-limit (60/min): dos
  espectadores del mismo amigo → 429.
- F-6: barrer sesiones federadas no para el ffmpeg (vive ~5 min).
- F-7: los fallos de auth entre servidores no se auditan.
- F-8: revocar un amigo no limpia shares, caché ni progreso.
- F-9: invitación de un solo uso no atómica con el alta del peer.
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
