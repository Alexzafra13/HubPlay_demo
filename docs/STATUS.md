# Estado del proyecto

> Leer al empezar; actualizar al cerrar. Solo lo vivo (lo hecho está en
> el git log). Una línea por punto, máximo ~150 líneas.

Última actualización: **2026-12-09**.

## Cómo retomar

1. Leer este fichero (y `docs/ROADMAP.md` si toca decidir qué construir).
2. `git fetch origin main && git log --oneline -15 origin/main`: apuntar
   aquí lo que falte.
3. CI de `main` y PRs abiertos.
4. Comprobar que todo está verde antes de tocar nada:
   - `go build ./... && go vet ./... && go test ./...`
   - `golangci-lint run ./...` (v2.16.0)
   - `cd web && pnpm install --frozen-lockfile && pnpm exec tsc -b && pnpm test --run && pnpm exec knip && pnpm exec eslint .`
5. Seguir "Próxima sesión".

## Estado

MVP funcional. Go 1.27.5, Node 24, React 19 + Vite 8. Tests verdes
(SQLite; CI también Postgres 16). Dependencias al día a 2026-12-09.
Producción (TV, `192.168.1.100:8097`) **sin desplegar** desde
antes del 2026-11-26.

## Próxima sesión

1. **Desplegar `main` en la TV** (`docker compose pull && docker compose
   up -d`; migra a la 059 con copia previa de la BD) y probar: orden de
   canales tras "Actualizar canales", admin en el móvil, invitar a un
   amigo, QR de emparejado, saltos y pausas largas, series de amigos.
   Guías en `docs/operations/`.
2. Arreglar lo que salga de esa prueba.
3. **Alpine 3.21 → 3.24** (imagen Docker): 3.21 ya no tiene soporte,
   pero el salto lleva ffmpeg de 6.1 a 8.1 y no se ha podido probar.
   Hacerlo después del punto 1, en un commit propio, y repetir la
   prueba de reproducción (saltos, transcode, IPTV).
4. Revisión fase 2 (claridad), lo que queda abajo.
5. Pilar 2: indexar keyframes en segundo plano tras el escaneo.

## Revisión del proyecto

- **Fase 1 (fallos): terminada.** Sin leer a fondo: detector de intros,
  `imagerefresh.go`, repos de `db` salvo migrador/SQLite/cuotas, paneles
  web de usuarios y auditoría.
- **Fase 2 (claridad, sin cambiar comportamiento): en curso.** Queda:
  - Ficheros grandes: `stream/manager.go`, `handlers/iptv/iptv_channels.go`,
    `provider/tmdb.go`, `run()` en `cmd/hubplay/main.go`; web `MainNav`,
    `EPGGrid`, `VideoPlayer`.
  - `auth.Service`: fachada con 4 sub-servicios y campos duplicados.
  - Comentarios largos en inglés → español corto al tocar cada fichero.

## Dependencias

- TypeScript se queda en 6.0: typescript-eslint aún no admite TS 7.
- 4 avisos moderados de glob/minimatch dentro de `workbox-build` (solo
  build); se van cuando workbox suba glob.
- PRs de Dependabot ya cubiertos por `main`: cerrarlos si no se cierran
  solos.

## Pendientes abiertos

Los heredados de audits antiguos están sin verificar.

**Reproducción e IPTV**
- Topes de transcode: se comprueban y se arranca sin reservar el hueco.
- `ManagedSession.Session`: escrito bajo lock, leído sin él (teórico).
- Descarga de imágenes: resuelve y luego conecta (DNS rebinding); con
  `HTTP(S)_PROXY` el dialer vería la IP del proxy. Decidir.
- Con la ayuda de atajos abierta, espacio/flechas siguen mandando.
- Upstream IPTV finito que ffmpeg procesa entero → 502.
- Tests que faltan: ffmpeg real en transcode; seek/429/restart con
  `-race`; trickplay TryLock.

**Biblioteca**
- Carpeta vaciada del todo: sus items no pasan a "no disponible" (a
  sabiendas: no se distingue de un NAS desmontado).
- TMDb/Fanart: un 404 devuelve metadatos vacíos, no error. Comprobar que
  no pisan metadatos buenos al reescanear.
- `enrichIfMissing` reconsulta TMDb en cada escaneo (lo amortigua la caché).

**Auth**
- Un perfil sin PIN puede cambiar al titular si este no tiene PIN: avisar
  en la UI.
- El usuario se lee dos veces por request mutante.
- El access token vive hasta 15 min tras cerrar sesión o cambiar clave.

**Federación**
- Fallos de auth entre servidores solo van al log (F-7).
- Revocar deja filas huérfanas (F-8). `advertised_url` se fía de
  `X-Forwarded-Host` (F-11). `aud` multivaluado (F-12). Goroutines de
  pairing sin drenar al apagar (F-13).
- Transcode federado: no se puede saltar más allá de lo codificado.
- "Seguir viendo de tus amigos" no muestra episodios.

**Torrent**
- Sin tests de handler `Play`/`HLS*`; el reaper del torrent puede
  adelantarse al del VOD (T-6).
- Dos torrents con el mismo `Name` comparten carpeta temporal.
- `DownloadAll` baja también basura; una copia a medias deja ficheros.

**Subidas**
- Dos subidas con el mismo nombre a la vez: la segunda da error.
- Cancelar durante `Finish` devuelve la cuota dos veces; una subida
  perdida por reinicio no la devuelve.
- La web no avisa del nombre saneado (`Ocean's` → `Ocean_s`).
- `POST /libraries/{id}/folders` devuelve la ruta absoluta del servidor.

**Config y operación**
- Apagar con la web abierta espera los 30 s (SSE abiertos). Decidir cómo
  cortarlos.
- `config.Save` guarda la config entera: los `${VAR}` quedan sustituidos.
  Decidir: guardar solo lo tocado.
- `trusted_proxies` incluye la red de Docker: con userland-proxy se cree
  el XFF de cualquiera.
- Sin validar `bind`/`base_url`; `hubplay.example.yaml` incompleto; sin
  alertas ni copia periódica; `/health` muestra el error crudo de BD.
- `POST /setup/libraries` no usa snake_case; `/health` sin `/api/v1`
  devuelve la SPA.

**Web**
- `auth.bootstrap` cierra sesión si el refresco falla por red. Decidir.
- Renombrar en subidas solo refresca la carpeta de origen.
- "Invitar a un amigo" enseña el enlace usado hasta recargar.
- TV en directo: "canal anterior" falla con el canal fuera del filtro.
- El escáner no avisa del final si falla al listar (el banner queda).
- Editar una biblioteca guarda solo su primera carpeta.
- No usa aún los hijos de series de amigos. Fase 2 del rediseño del
  admin. ESLint sin reglas type-aware; páginas grandes sin tests.

**Otros:** `SECURITY.md`, `CODEOWNERS`; quitar `/subtitles/external*` y
OpenSubtitles (sin uso).

## Acciones del operador

- Desplegar en la TV (arriba).
- Logs anteriores al 2026-11-30 pueden tener claves de TMDb/Fanart y de
  listas Xtream: no compartirlos; rotarlas si se compartieron.
- Tras la próxima release: `NSSM_EXPECTED_SHA256`, firma SignPath y
  probar el instalador de Windows.
