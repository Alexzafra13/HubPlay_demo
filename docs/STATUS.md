# Estado del proyecto

> **Leer al empezar cada sesión. Actualizar al cerrarla** (estado,
> pendientes y "Próxima sesión"). Solo lo vivo: lo terminado se borra de
> aquí (queda en el git log). Máximo ~150 líneas.

Última actualización: **2026-12-09**.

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

MVP funcional, cerca de early-production. Go 1.26.11. Backend: tests
verdes en SQLite (CI también con Postgres 16). Frontend: ~834 tests
vitest, `knip`/`tsc` limpios. Producción (servidor de la TV,
`192.168.1.100:8097`) **sin desplegar** desde antes del 2026-11-26.

## Revisión del proyecto (en curso, desde 2026-11-30)

**Fase 1 — fallos, por bloques.** Leer el código, arreglar lo verificado
con un test que falle sin el arreglo, apuntar aquí solo lo que quede (lo
arreglado está en los commits).

Bloques 1–7 hechos (`auth`, `stream`, `library`, `iptv`, `federation`,
`torrentstream`/`upload`, `db`/`config`/`cmd`): los arreglos están en los
commits `fix(...)`. Sin leer a fondo: detector de intros,
`imagerefresh.go` y los repos de `db` salvo migrador, SQLite y cuotas.

| # | Bloque | Estado |
|---|---|---|
| 8 | Frontend (`web/`) | ⏳ en curso (2026-12-09) |

Bloque 8, hecho: cliente HTTP y auth, SSE (`eventBus` y los
`EventSource` propios), reproductor (`useHls`, salto inicial, progreso,
teclado, overlays), `usePlayback`, subidas (tus), `/pair` y `/link`, TV
en directo (`useLiveHls`, store), `WhoIsWatching`, búsqueda,
`PeerItemDetail`, claves de caché de TanStack, migración de BD,
refresco M3U, invitaciones. Falta leer a fondo: el resto de paneles de
admin (usuarios, bibliotecas, logs, auditoría), ajustes y la página
`LiveTV`/EPG.

Al revisar un bloque, recortar su doc de `docs/reference/` si lo tiene.

**Fase 2 — claridad (pedida por el usuario; sin cambiar comportamiento,
cada paso con los tests en verde).** Ficheros más grandes (2026-11-30):

- Go: `db/channel_repository.go` 999, `db/user_repository.go` 981,
  `iptv/proxy.go` 968, `db/item_repository.go` 930,
  `handlers/federation/federation_admin.go` 915, `handlers/me/me_home.go`
  906, `cmd/hubplay/main.go` 770.
- Web:
  `player/PlayerControls.tsx` 1195,
  `pages/Uploads.tsx` 1066, `pages/WhoIsWatching.tsx` 914.

Candidatos ya vistos: en web, el cálculo de progreso repetido tres veces
en `useProgressReporter`, un `if` vacío en `useHls`, `PeerItemDetail`
compara `strategy` con `direct_play` cuando el servidor manda
`DirectPlay` (siempre cae a HLS, que es lo correcto: dejarlo explícito),
invalidaciones de claves sin query (`favorites`, `progress`,
`users/*/permissions`) y `getFavorites` sin uso; comentario de `DisableWriteDeadline` repetido en
otros handlers (en media ya es `longResponse`); copia de `waitForFile` en
`federation`; fachada `auth.Service` con 4 sub-servicios embebidos y
campos duplicados; tests de TMDb/Fanart que no prueban el `get()` real
(URL base constante); comentarios largos en inglés; ~145 ficheros sin
`gofmt` (commit aparte, sin mezclar). Lo ya partido está en el git log.

## Próxima sesión (en orden)

Lo de los bloques 6 y 7 está en `main`. Las dos tandas del bloque 8
(2026-12-09) están en la rama `claude/jolly-clarke-v8fpmi`, pendiente de PR.

1. **Desplegar `main` en el servidor de la TV** (`docker compose pull &&
   docker compose up -d`; arranca con la migración 059 y copia previa de
   la BD) y probar: orden estándar de canales que sobrevive a "Actualizar
   canales", admin en el móvil, invitar a un servidor amigo, QR de
   emparejado, saltos y pausas largas en la tele, series de amigos.
   Guías: `docs/operations/panel-admin.md`,
   `docs/operations/servidores-amigos.md` y el `project-status.md` de la
   app (§0).
2. Lo que salga de probar en la TV, primero.
3. Revisión fase 1: **bloque 8 (frontend `web/`)**, lo que falta (arriba).
4. Pilar 2: indexar keyframes en segundo plano tras el escaneo.

## Pendientes abiertos

Los heredados de los audits de junio–septiembre están **sin verificar**:
se confirman al revisar su bloque.

**Reproducción e IPTV**
- Los topes de sesiones de transcode se comprueban y luego se arranca
  sin reservar el hueco (dos usuarios a la vez pueden pasarse en uno).
- `ManagedSession.Session` lo cambia el reinicio bajo lock y el handler
  lo lee sin él: carrera teórica.
- B2: la descarga de imágenes (`imaging`) aún resuelve y luego conecta
  (DNS rebinding). Respeta `HTTP(S)_PROXY`, así que validar en el
  `Control` del dialer vería la IP del proxy: decidir antes de tocar.
- Web: con la ayuda de atajos abierta, espacio/flechas siguen
  controlando el vídeo (Escape ya la cierra sin cerrar el reproductor).
- Tests que faltan: integración ffmpeg real en `stream/transcode`;
  restart por seek / 429 / Stop↔Restart con `-race`; trickplay TryLock.
- IPTV: un upstream finito que ffmpeg procesa entero antes del primer
  segmento acaba en 502.

**Biblioteca**
- A sabiendas: una carpeta de biblioteca vaciada del todo no pasa sus
  items a "no disponible" (no se distingue de un NAS desmontado).
- `enrichIfMissing` reconsulta TMDb en cada escaneo por los items sin
  imágenes (lo amortigua la caché de 7 días en memoria).

**Auth (decisiones o menores)**
- Un perfil sin PIN puede cambiar al titular (admin) si este no tiene
  PIN: avisar en la UI de poner PIN al perfil admin.
- `EnforcePasswordChange` y `ValidateToken` leen el usuario dos veces
  por request mutante.
- El access token vive hasta 15 min tras cerrar sesión o cambiar la clave.

**Federación**
- F-7: fallos de auth entre servidores sin auditar ni
  `EventPeerKeyMismatch` (solo log).
- F-8 (resto): revocar deja filas huérfanas (no se ven).
- F-11: `advertised_url` se fía de `X-Forwarded-Host`. F-12: `aud`
  multivaluado aceptado. F-13: goroutines de pairing sin drenar al apagar.
- Transcode federado: el amigo no puede saltar más allá de lo codificado.
- "Seguir viendo de tus amigos" no muestra episodios.

**Torrent**
- Tests de handler `Play`/`HLSPlaylist`/`HLSSegment`; refcount explícito
  del torrent desde el VOD (T-6): si el reaper del torrent (5 min) se
  adelanta al del VOD, éste sigue con el lector viejo hasta que ffmpeg
  falla y se reinicia.
- Dos torrents con el mismo `Name` comparten carpeta de scratch: soltar
  uno borra los datos del otro.
- `DownloadAll` baja también la basura (.nfo, .exe) aunque solo se copian
  vídeos y subtítulos; una copia que falla a medias deja ficheros en la
  biblioteca.

**Subidas**
- Dos subidas simultáneas con el mismo nombre a la misma carpeta: la
  segunda acaba en "error" (comprobar y renombrar no es atómico).
- Cancelar (DELETE) mientras corre `Finish` devuelve la cuota dos veces
  (el repo la deja en 0, no negativa). Subidas perdidas por un reinicio:
  el GC borra el disco pero no devuelve la cuota.
- La web detecta colisiones con el nombre original y el servidor guarda
  el saneado (`Ocean's.mkv` → `Ocean_s.mkv`): no avisa.
- `POST /libraries/{id}/folders` devuelve `abs_path` (ruta del servidor).

**Config y operación**
- Apagar con la web abierta tarda los 30 s enteros: `Shutdown` espera a
  `/me/events` (SSE), que no acaba sola, y los servicios se paren con el
  plazo vencido. Decidir: cortar los SSE al apagar (`RegisterOnShutdown`
  con un ctx propio) o también las peticiones en curso (`BaseContext`).
- `config.Save` vuelca toda la config en memoria: tras el asistente o un
  cambio de BD desde el panel, los `${VAR}` del YAML quedan sustituidos
  por su valor (rotar la variable ya no hace nada) y si hay
  `HUBPLAY_DATABASE_*` en el entorno, el cambio de BD del panel se
  ignora al arrancar. Decidir: guardar solo las claves tocadas.
- `trusted_proxies` por defecto incluye `172.16.0.0/12` (Docker): con el
  userland-proxy de Docker todo cliente llega como el gateway y su XFF
  se cree. Con el NAT normal se ve la IP real.
- M23 (resto): sin validar `bind` ni `base_url`.
- M24: `hubplay.example.yaml` incompleto (`rate_limit`, `iptv.transmux`).
- M21: sin alertas más allá de logs. M6: sin copia periódica en `deploy/`.
- B6: `/health` sin auth devuelve el texto crudo del error de BD.
- `POST /setup/libraries` no usa snake_case; `/health` sin `/api/v1`
  devuelve la SPA.

**Frontend:** `auth.bootstrap` cierra la sesión local si el refresco
falla por red (servidor reiniciando), no solo por 401: decidir.
Renombrar en el explorador de subidas solo refresca la carpeta de
origen. La tarjeta "Invitar a un amigo" sigue enseñando el enlace ya
usado hasta recargar. TV en directo: con el canal fuera de la lista
filtrada, "canal anterior" salta al penúltimo. El escáner no publica
`library.scan.completed` si falla al listar los items (el banner queda). ESLint sin reglas type-aware; páginas grandes sin tests;
fase 2 del rediseño del admin; la web no usa aún los hijos de series de
amigos.

**Otros:** Dependabot (cerrar los cubiertos #547, #543, #542, #511, #532;
decidir react-router 8; menores uno a uno); `SECURITY.md`, `CODEOWNERS`;
retirar `/subtitles/external*` + OpenSubtitles (sin uso).

**Acciones de operador (no código)**
- Desplegar en el servidor de la TV.
- Logs antiguos (anteriores al 2026-11-30) pueden contener la API key de
  TMDb/Fanart y usuario/clave de listas IPTV Xtream: no compartirlos;
  rotar esas claves si se han compartido.
- `NSSM_EXPECTED_SHA256` tras la próxima release; SignPath para firmar
  el instalador Windows (`docs/reference/windows-installer-signing.md`) y
  probar ese instalador.
