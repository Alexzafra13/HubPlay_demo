# Estado del proyecto

> Leer al empezar; actualizar al cerrar. Solo lo vivo (lo hecho está en
> el git log). Una línea por punto, máximo ~150 líneas.

Última actualización: **2026-12-16**.

## Cómo retomar

1. Leer este fichero (y `docs/ROADMAP.md` si toca decidir qué construir).
2. `git fetch origin main && git log --oneline -15 origin/main`: apuntar
   aquí lo que falte.
3. CI de `main` y PRs abiertos.
4. Comprobar que todo está verde antes de tocar nada:
   - `go build ./... && go vet ./... && go test ./...`
   - `golangci-lint run ./...` (v2.16.0; el que trae la nube es más viejo y
     no arranca: `GOTOOLCHAIN=go1.27.5 go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0`)
   - `cd web && pnpm install --frozen-lockfile && pnpm exec tsc -b && pnpm test --run && pnpm exec knip && pnpm exec eslint .`
5. Seguir "Próxima sesión".

## Estado

MVP funcional. Go 1.27.5, Node 24, React 19 + Vite 8. Tests verdes
(SQLite; CI también Postgres 16). Dependencias al día a 2026-12-09.
Cada push a `main` publica la imagen `ghcr.io/alexzafra13/hubplay_demo:latest`;
un servidor ya instalado no cambia hasta que se actualiza (ver abajo).

## Próxima sesión

Camino a 1.0: `docs/ROADMAP.md` → "Versión 1.0".

1. **Probar en el servidor real.** La imagen de `main` ya lo trae todo;
   desde la nube no se puede comprobar:
   - Online: reproducir, saltar y cambiar de fuente con fuentes reales; la
     CPU (sin GPU no recodifica salvo "Convertir igualmente"); textos en
     español (necesita clave de TMDb).
   - Vincular la TV escaneando el QR desde `/link` (arreglado el
     2026-12-14; la cámara exige `https`).
   - TV: importar TDTChannels desde España y que baje la guía.
   - Cristal en móvil y tele reales: emulado sin GPU, cualquier página va
     a ~8 fps al desplazarse.
   - En Docker el índice de keyframes y los subtítulos iban a `/keyframes`
     y `/subtitles` (raíz, sin permiso): el índice no se guardaba y se
     rehacía la biblioteca entera en cada escaneo (CPU ~125 % en reposo).
     Arreglado el 2026-12-16 (ahora dentro de `/cache`); en el servidor ya
     no sale el aviso y el índice se guarda. Falta, tras la primera pasada:
     CPU en reposo y que el siguiente escaneo no lance ffprobe.
   - Indexado (2026-12-16): MP4 por su tabla de muestras (exacto, sin leer
     el vídeo) y MKV por sus Cues si 5 muestras confirman GOP cerrado; el
     resto, y los MKV de x265 con GOP abierto, leen el fichero entero.
     En el servidor (957 ficheros: 861 MKV H.264, 67 MP4, 27 MKV HEVC):
     mediana 0,67 s en MKV H.264 y 0,02 s en MP4; un 5 % de MKV H.264
     aún lee entero (hasta 2,5 min). El log dice ahora `method` y
     `reason`: mirar por qué y si se puede evitar. El ffprobe del indexado
     va con nice 10 e E/S idle.
   - Arreglado el 2026-12-16 tras probar en el servidor: los escaneos
     programados se repetían cada 15 min (miraban la fecha de edición,
     no la del último escaneo); el online analizaba la fuente otra vez en
     cada salto (17 s): ahora una vez por fuente, falta medir cuánto baja;
     una fuente caída se recuerda 10 min y el motivo es el real (429 ya no
     sale como "sin rangos"); cerrar el reproductor para la conversión
     (DELETE /addons/hls/{key}); peticiones que van bien, en DEBUG.
   - Medido después (2026-12-16): CPU en reposo 1,9 % (antes ~125 %),
     disco en reposo 0, escaneos solo al arrancar, saltar 11 s (antes 17),
     al cerrar el reproductor ffmpeg se para en <4 s.
   - Arreglado el 2026-12-16: el idioma de audio elegido se ignoraba en
     fuentes directas (MP4 H.264+AAC sonaba con su primera pista): ahora
     remux si la elegida no es la primera, y aviso si la fuente no tiene
     ese idioma; Descubrir no espera más de 3 s a un add-on; MKV con Cues
     incompletos usan los que hay (GOP cerrado, huecos ≤12 s).
   - Descubrir (2026-12-16, como Stremio): enseña lo que existe en los
     catálogos y solo quita lo ya sabido sin fuente; las fuentes se piden
     al abrir la ficha. Comprobar al buscar gastaba el cupo de Torrentio
     (30 títulos sin fuente cada 10 min por IP) y luego no dejaba ver.
   - Prueba del 2026-12-16 15:00 en el servidor, arreglado: el cliente
     reintentaba 3 veces un 502 de /addons/play (lo hace con todas las GET
     5xx; play y la búsqueda ya no); el mismo enlace con otra etiqueta era
     otra fuente; al cerrar la pestaña o la app no se paraba ffmpeg
     (pagehide + keepalive); la búsqueda devolvía null sin resultados,
     nunca quedaba recordada si un add-on tardaba, y la web lanzaba varias
     a la vez (ahora una por texto, cancelable, debounce 600 ms). Log
     nuevo: "fuente preparada" (idioma pedido, pista, modo),
     "vod session ready" (probe_ms, keyframe_ms, first_segment_ms) y
     "búsqueda" (hash del texto, reused, took_ms). Saltar sigue lento (11–
     21 s): medir con esos tiempos dónde se va. No hay reanudación online
     ("Seguir viendo" pendiente): el salto a 57:30 lo hizo el usuario.
   - Prueba del 2026-12-16 15:30: la web abierta seguía con la versión
     vieja (PWA): ahora al volver a la app busca versión nueva y recarga.
     Las huellas de audio de las series se comparaban enteras en cada
     escaneo (4,5 min de un núcleo): temporadas sin cambios se saltan
     (`/cache/fingerprints/seasons.json`). Búsqueda: comprobaciones en
     segundo plano y espera de 3 s. Pósters rotos recordados 1 h.
     Fuentes "sin soporte de rangos" (la mayoría de las caídas): ahora se
     leen de corrido (siempre HLS, solo se salta dentro de lo convertido,
     sin menú de audio); probado con ffmpeg real (MKV y MP4 faststart; un
     MP4 con moov al final sigue fallando y pasa a la siguiente).
     Prueba del 2026-12-16 16:00: arrancar ~2 s, saltar ~4 s, cada fuente
     caída una vez. Arreglado: las etiquetas en mayúsculas (LANGUAGE) se
     leían vacías y pedir castellano caía en la pista 0 (hindi) en vez de
     inglés; la ficha solo ofrece los idiomas que citan las fuentes. El log
     dice por qué se pide cada fuente (why: caida, error, atasco, manual,
     salto, audio) y, si falla, el host y el texto del error.
     Pendiente: ver con ese log la causa de los "status 400" y de un salto
     a mitad de película justo al empezar (¿un toque en la barra?);
     "Seguir viendo" online.
   - Audio local convertido a AAC por segmento: solo cuando el navegador
     no admite el códec (AC3/E-AC3/DTS); a propósito, para saltos exactos.
   - De antes: orden de canales tras "Actualizar canales", admin en el
     móvil, invitar a un amigo, saltos y pausas largas, series de amigos,
     ffmpeg 8.1 con vídeo real, películas sin match en TMDb y carpetas
     `[tmdbid-N]`, series que TMDb renombra, indexación de keyframes en
     una biblioteca grande, login de iPhone con autorrelleno, Colecciones
     con sagas reales y `reset-password` dentro de Docker.
2. **Online (add-ons Stremio).** Cómo funciona: `ARCHITECTURE.md` →
   `addons`. Falta:
   - "Seguir viendo", subtítulos, botón "Reproducir" de una serie e
     indicador de carga tras saltar a lo no convertido.
   - Inicio (2026-12-17): filas de TMDb (tendencias, cines, próximamente,
     "Popular en Netflix/Prime/Disney+/Max/Movistar Plus+/Apple TV+/
     SkyShowtime" en el país; las demás plataformas del país, apagadas).
     "Personalizar inicio" tiene ya todas las filas (biblioteca,
     recomendaciones, amigos, online, add-ons, TMDb): las que no pueden
     tener nada salen "Sin contenido" y no se encienden; país elegible
     (preferencia `home.region`). Sin probar con clave real de TMDb.
   - Ideas de Stremio: siguiente episodio con la misma release
     (`behaviorHints.bingeGroup`), recordar la fuente que funcionó,
     add-on de subtítulos (OpenSubtitles). Torrents: el disco se llena si
     se ve entero (baja todo el fichero); un búfer limitado exige otro
     almacenamiento de anacrolix.
   - Probado en el servidor (2026-12-16): sin recodificar (copy), ffmpeg
     19–28 % de CPU; arrancar 8 s, saltar 18,6 s (lento, mirar). Bajaba la
     fuente a toda velocidad (5,3 GB en 90 s) y dejaba la película entera
     en disco: ahora lee al doble de la reproducción y al arrancar borra
     las conversiones viejas. Falta: parar la conversión al cerrar el
     reproductor (hoy sigue hasta 5 min sin uso).
   - Ocultar y ordenar listas en Admin → Fuentes (con 3 add-ons, 22 filas).
   - Al recodificar no se frena en pausa; el HDR sale sin tonemap.
   - Episodios de series en inglés; "Lo más visto" es "Featured" de
     Cinemeta (no hay datos de lo más visto de verdad).
   - Torrentio (2026-12-16, sin probar en el servidor): con debrid en su
     URL solo se ofrece lo que el debrid ya tiene; sin debrid, con el
     interruptor "Ver torrents en el servidor" de Admin → Fuentes (sin
     reiniciar), se ven con el motor (episodio exacto de un pack,
     trackers del add-on, ≥3 seeders, no empieza si no cabe en disco).
     Guía y VPN: `docs/operations/fuentes-online.md`. En el servidor
     (22:09) Torrentio daba 403 al User-Agent de Go (arreglado) y 429 a
     la ráfaga de comprobaciones de una búsqueda: ya no se comprueba al
     buscar; las de Inicio, una por segundo y 12 por add-on cada 10 min;
     lista de fuentes recordada 10 min; un 429 pausa el add-on hasta su
     siguiente ventana y la web dice "limitando, reintenta". Prueba de
     las 23:00: "Español" en una fuente solo en inglés (el texto miente):
     ahora Admin → Fuentes → Idiomas de las fuentes (p. ej. solo
     castellano) filtra por texto y, al prepararla, por las pistas reales;
     torrent sin pares falla a los 20 s, no a los 60. Castellano y latino
     se eligen aparte (por texto y por pistas; una pista "spa" sin más
     cuenta como castellano). Prueba de las 00:33: 8 de 10 fuentes caían
     (sin pares, sin disco): ahora los torrents van por seeders, los que
     no caben en disco no se ofrecen y la web dice por qué saltó una;
     al recargar, el manifest cancelado se recordaba como caído (70
     avisos) y /collections y /me/home/* daban 500: arreglado (499).
     Al arrancar se borran transcodificaciones y torrents viejos. Probar: arranque y
     saltos de un torrent, y que Admin → Fuentes diga "Debrid"/"Solo da
     torrents". Add-ons de subtítulos sin usar.
   - Add-ons probados: HdHub va (.mkv y .m3u8) pero falla a ratos;
     PenguPlay pide sesión; Comet y Sootio piden debrid; Nuvio y
     Webstreamr, retirados; el filtro por género del add-on de TMDB da 504.
3. **App de TV** (`Hubplay_Demo_Android`): al empezar, pedir que se añada
   ese repo (con escritura) y leer su `docs/memory/project-status.md`. En
   la nube hay que instalar SDK y Gradle (su §2).
4. **Cristal líquido** (cómo está hecho: `ARCHITECTURE.md`; reglas:
   `CONVENTIONS.md` → Frontend). Queda con el aspecto viejo, de más a menos
   visible: tablas y cajas internas de admin (`bg-bg-card`), diálogos de
   metadatos, asistente de instalación y cambio de contraseña, `Input` y
   pestañas de TV en vivo y de la ficha. Pendiente: cargar el motor en
   diferido; al marcar un permiso en admin se repintan ~3 s los botones.
   Ideas: imágenes de programa en la guía (`icon_url`, necesita proxy por
   la CSP); "Explorar" (`?tab=explorar`) ya no tiene entrada: quitarlo o
   darle sitio.
5. **TV pública.** Ninguna lista trae Antena 3, Telecinco, laSexta ni
   Cuatro. Los canales con varias opciones salen numerados: unos son salas
   (Senado 1–8) y otros espejos (Alcarria TV 1–2), y TDTChannels no los
   distingue. Con TDTChannels e iptv-org a la vez, cada canal sale dos
   veces. EnerGeek Retro/Fan: no se sabe si el doblaje es latino.

## Revisión del proyecto

- **Fase 1 (fallos): terminada.** Sin leer a fondo: detector de intros,
  `imagerefresh.go`, repos de `db` salvo migrador/SQLite/cuotas, paneles
  web de usuarios y auditoría.
- **Fase 2 (claridad): terminada.** Partidos los ficheros grandes y
  `run()`. `VideoPlayer` y `auth.Service` se quedan como están: ya
  delegan en hooks / sub-servicios. Comentarios largos en inglés →
  español corto al tocar cada fichero.

## Dependencias

- TypeScript se queda en 6.0: typescript-eslint aún no admite TS 7.
- 4 avisos moderados de glob/minimatch dentro de `workbox-build` (solo
  build); se van cuando workbox suba glob.
- PRs de Dependabot: todos cerrados a 2026-12-09 (ya cubiertos).
- Release: los dos de macOS se compilan en Linux (los Macs de GitHub a
  menudo no se asignaban y cancelaban la release); el instalador de
  Windows descomprime con 7z.

## Pendientes abiertos

Los heredados de audits antiguos están sin verificar.

**Reproducción e IPTV**
- Topes de transcode: se comprueban y se arranca sin reservar el hueco.
- `ManagedSession.Session`: escrito bajo lock, leído sin él (teórico).
- Descarga de imágenes: resuelve y luego conecta (DNS rebinding); con
  `HTTP(S)_PROXY` el dialer vería la IP del proxy. Decidir.
- Upstream IPTV finito que ffmpeg procesa entero → 502.
- IPTV con QSV no fija `-b:v`: desde ffmpeg 7 eso es CQP, no VBR.
- Tests que faltan: ffmpeg real en transcode; seek/429/restart con
  `-race`; trickplay TryLock.

**Biblioteca**
- Carpeta vaciada del todo: sus items no pasan a "no disponible" (a
  sabiendas: no se distingue de un NAS desmontado).
- TMDb/Fanart: un 404 devuelve metadatos vacíos, no error. Comprobar que
  no pisan metadatos buenos al reescanear.
- `enrichIfMissing` reconsulta TMDb en cada escaneo (lo amortigua la caché).
- `ImageRefresher.RefreshForLibrary` solo mira los 50 primeros items
  raíz. Comprobar si es a propósito.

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
- Sin validar `bind`/`base_url`; sin alertas ni copia periódica; `/health` muestra el error crudo de BD.
- `POST /setup/libraries` no usa snake_case; `/health` sin `/api/v1`
  devuelve la SPA.

**Web**
- `auth.bootstrap` cierra sesión si el refresco falla por red. Decidir.
- Renombrar en subidas solo refresca la carpeta de origen.
- TV en directo: "canal anterior" falla con el canal fuera del filtro.
- El escáner no avisa del final si falla al listar (el banner queda).
- Editar una biblioteca guarda solo su primera carpeta.
- Fase 2 del rediseño del admin. Páginas grandes sin tests.

**Otros:** `CODEOWNERS`; activar el aviso privado de vulnerabilidades
en GitHub (lo cita `SECURITY.md`).

## Acciones del operador

- Actualizar un servidor (opcional, cuando se quiera probar): en la
  carpeta del `docker-compose.yml`, `docker compose pull && docker compose
  up -d`. Migra la BD sola (copia previa). Guías en `docs/operations/`.
- Contraseña de admin olvidada: `docker exec -it hubplay hubplay
  reset-password <usuario>` (detalle en `docs/operations/panel-admin.md`).
  En el servidor del usuario hubo un `/mnt/hubplay/copia-clave/` con la BD
  previa al reinicio manual del 2026-12-11: borrarlo si sigue ahí.
- Sin GPU, el online no recodifica salvo que se pida; `disable_reencode:
  true` (sección `torrent`) lo apaga del todo.
- Una URL de manifest con debrid (Torrentio configurado) lleva la clave
  del debrid: tratarla como una contraseña.
- "Ver torrents en el servidor" (Admin → Fuentes) expone la IP del
  servidor a los pares: solo detrás de una VPN (gluetun, en `docs/operations/fuentes-online.md`).
- Logs anteriores al 2026-11-30 pueden tener claves de TMDb/Fanart y de
  listas Xtream: no compartirlos; rotarlas si se compartieron.
- Claves incluidas de TMDb y fanart.tv: crearlas (TMDb → Ajustes → API;
  fanart.tv → "Get an API key", clave de proyecto) y guardarlas en GitHub
  → repo → Settings → Secrets and variables → Actions como
  `TMDB_API_KEY` y `FANART_API_KEY`. La imagen Docker y la release las
  meten en el binario; sin ellas todo sigue pidiendo clave al admin. Uso
  no comercial; el aviso de TMDb está en Ajustes → Acerca de.
- Tras la próxima release: `NSSM_EXPECTED_SHA256`, firma SignPath y
  probar el instalador de Windows.
