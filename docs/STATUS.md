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
   - Fichas (2026-12-21): tráiler solo en el idioma de la app (los
     guardados antes en inglés siguen hasta actualizar metadatos);
     portada 16:9 en el móvil; textos secundarios en blanco translúcido;
     página de saga con la portada de las fichas, "Continuar/Siguiente" y
     carátulas de sus películas con visto y progreso.
   - Títulos (2026-12-21): 184 películas tenían el nombre del fichero
     ("Misión imposible (1996)") aunque estaban identificadas: se
     identificaron con una versión vieja que no guardaba el título, y al
     tener imágenes no se volvían a enriquecer. El siguiente escaneo les
     pone el de TMDb (una petición por película, solo una vez; respeta los
     bloqueos). En el log: "item title changed" / "failed to fix item
     title". Las fechas se guardaban con time.String() ("m=+918.99"); ahora
     con _time_format=sqlite (las viejas se siguen leyendo).
   - Identificación (2026-12-21): ya no se coge el primer resultado de
     TMDb (va por popularidad: "Aladdin (1992)" acababa en el remake).
     Se puntúa título (también el original, sin acentos ni signos) y año;
     si ninguno convence se queda sin identificar y el log dice "no
     confident TMDB match". Solo afecta a lo nuevo o sin identificar: las
     ya mal emparejadas se corrigen con "Identificar".
   - Online: "Seguir viendo" y siguiente episodio (2026-12-20, abajo);
     textos en español y filas de TMDb (necesita clave de TMDb); arranque
     y saltos de un torrent; que Admin → Fuentes diga "Debrid"/"Solo da
     torrents".
   - Online, idioma (2026-12-20). En el servidor, un episodio daba 13
     fuentes "en castellano" y todas sonaban en inglés: la 🇪🇸 venía entre
     9 banderas (eran subtítulos) o el título decía "MULTI". Ahora solo
     cuenta lo explícito: una palabra (castellano, spanish, esp…) o la
     bandera con como mucho otra. El log dice en "fuentes filtradas" por
     qué vale cada una (`match`). Sin ninguna, o si todas resultan en otro
     idioma, el reproductor ofrece "Reproducir en otro idioma". Un torrent
     que deja de llegar se corta a los 15 s sin datos (antes, 50 s). Las
     que dieron otro idioma no vuelven a salir hasta reiniciar.
     Probar en el servidor. Antes (mismo día): el id del episodio llegaba
     codificado (`%253A`) y no había fuentes; las fichas `tmdb:N` daban 404.
     Probado en el servidor: con la regla nueva el 1×1 de "Orgullo y
     prejuicio" deja 1 de 43 (sin pares) y Dexter Resurrection arranca en
     castellano en 6,6 s. Si no queda ninguna en el idioma que funcione,
     el reproductor pasa solo a las de otros idiomas y lo dice arriba (con
     el botón se pulsaba "Reintentar" y se repetía la muerta). Un torrent
     sin pares no se vuelve a ofrecer en 10 min (`dropped.dead`); se corta
     a los 15 s (antes 20) sin primer trozo. La ficha avisa antes de
     reproducir si no hay audio en los idiomas elegidos (en series, mira
     el episodio que toca: una petición más a Torrentio al abrir la ficha).
     Las tarjetas dicen "Otro idioma" cuando ya se sabe (ficha abierta o
     comprobación de fondo; las de TMDb, tras abrir su ficha: se apunta
     su IMDb en memoria). Lo que solo está en otro idioma ya no se oculta
     de las filas de los add-ons (con la regla estricta se habría ido casi
     todo).
     Los subtítulos de los add-ons siguen sin hacer.
   - Vincular la TV escaneando el QR desde `/link` (la cámara exige `https`).
   - TV: importar TDTChannels desde España y que baje la guía.
   - Cristal en móvil y tele reales: emulado sin GPU va a ~8 fps.
   - Tras la primera pasada de indexado: que el siguiente escaneo no lance
     ffprobe. Un 5 % de MKV H.264 aún lee el fichero entero (hasta 2,5
     min): el log dice `method` y `reason`, mirar si se puede evitar.
   - Saltar en online va en 4–21 s según la fuente: medir con el log
     "vod session ready" dónde se va. Ver la causa de los "status 400".
   - Medido el 2026-12-16: CPU en reposo 1,9 %, escaneos solo al arrancar,
     ffmpeg se para en <4 s al cerrar el reproductor.
2. **Online (add-ons Stremio).** Cómo funciona: `ARCHITECTURE.md` →
   `addons`. Hecho el 2026-12-20: "Seguir viendo" online (en la fila de
   Inicio, junto a la biblioteca, por fecha), "Reanudar" en películas,
   "Continuar · T1 · E2" en series y, al acabar un episodio, el siguiente
   con la misma release (`bingeGroup`). Falta:
   - Add-on caído (2026-12-20, 16:13: la operadora devolvía un
     certificado falso a Torrentio por IPv4, bloqueo de Cloudflare en
     horario de fútbol): ahora se dice "no responde" con el motivo (tls,
     timeout, 429, 5xx, red) en vez de "ninguna fuente", se reintenta a
     los 30 s, 1 min y cada 5 min con el último manifest bueno, el aviso
     sale solo al fallar de verdad y Admin → Fuentes dice último OK y
     último error. Salidas: VPN o IPv6 (guía §4). Proxy solo para add-ons:
     no hecho (la VPN ya lo cubre todo).
   - Torrents (2026-12-21, tras probar en el servidor: Spider-Man bajó
     bien, 15 GB en 25 min): cada fuente probada y descartada dejaba su
     sesión abierta 5 min y la siguiente película fallaba con 12 fuentes
     ("max sessions"). Ahora se cierra al descartarla o al cerrar el
     reproductor; con el cupo lleno se cierra la más vieja sin nadie
     viéndola (90 s sin lecturas) y, si no hay, "TORRENTS_BUSY" (la web
     no prueba más). Lo que no cabe en el scratch (/cache, disco del
     sistema) baja en `.hubplay-torrent` de la biblioteca con más sitio, y
     las descargas en la de su biblioteca y luego solo se mueven; el
     escáner salta carpetas ocultas. Descargas: 2 a la vez, el resto en
     cola. Probar en el servidor.
   - Descargas en la barra de arriba (admin, 2026-12-21): anillo con el
     progreso al navegar y, al pulsarlo, la lista; el progreso llega por
     /me/events (torrent.download), sin sondear (refresco cada minuto).
     Cada descarga con póster, título, año o episodio, velocidad y lo que
     falta (calculados en la web con los eventos); en el móvil, hoja desde
     abajo; terminada, lleva a su ficha.
   - Descarga que falla al pasar a la biblioteca (2026-12-21, Sherlock
     Holmes: quedó como "….mkv.part" y se perdieron 12 GB): ahora vale el
     .part completo, se mueve (no copia), la carpeta final se crea ya con
     el fichero y se quita si queda vacía, y si falla lo bajado se queda
     (un día) con "Reintentar" (`/addons/downloads/{id}/retry`), que lo
     comprueba sin volver a bajarlo.
   - Audio en la biblioteca (2026-12-21): sin idioma elegido en Ajustes
     suena el de la app (antes, la pista por defecto del fichero, casi
     siempre inglés); castellano y latino se distinguen (región o
     "Latino" en el título) y, si falta el pedido, el otro español.
   - Velocidad (2026-12-21): puerto 42069 TCP/UDP publicado en los
     compose (el del servidor hay que añadirlo a mano y abrirlo en el
     router); Admin → Fuentes dice si llegan pares de fuera y deja elegir
     la subida mientras baja (mínima, media, sin límite); 80 conexiones
     por torrent. La lista de descarga enseña de entrada solo las fuentes
     con audio confirmado en tu idioma. Antes de bajar se comprueba el
     fichero de verdad (`/addons/download/check`: ffprobe del principio,
     hasta un minuto): si no es la resolución que dice o no trae tu
     idioma, avisa y se elige "Descargar igualmente" u otra.
   - Elegir qué descargar (2026-12-21): cada fuente dice su calidad
     (`addons/quality.go`: resolución, origen, códec, HDR, audio, grupo,
     del nombre de la release), el audio que confirma (no la ristra de
     banderas), peso y velocidad (por los pares); filtros por calidad y
     "En castellano", una recomendada (tu idioma, 1080p, con pares, sin
     CAM) y aviso si es grabada en el cine.
   - Descargar a la biblioteca (2026-12-20, probado el 21 en el servidor):
     botón en la ficha online (admin) y por episodio; solo torrents (los
     enlaces debrid, pendiente). Solo el fichero del episodio, con nombre
     `Título (Año) [tmdbid-N]` y en la carpeta de la serie si ya está;
     subida 64 KB/s mientras baja, nada al acabar. Guía:
     `docs/operations/fuentes-online.md` §3. Falta: temporada entera, y una
     lista de descargas fuera de la ficha.
   - Subtítulos (add-on OpenSubtitles) e indicador de carga tras saltar
     a lo no convertido; recordar la fuente que funcionó.
   - Torrents: el disco se llena si se ve entero (baja todo el fichero);
     un búfer limitado exige otro almacenamiento de anacrolix.
   - Ocultar y ordenar listas en Admin → Fuentes (con 3 add-ons, 22 filas).
   - Al recodificar no se frena en pausa; el HDR sale sin tonemap.
   - Episodios de series en inglés; "Lo más visto" es "Featured" de
     Cinemeta (no hay datos de lo más visto de verdad).
   - Fuentes sin rangos con el moov al final fallan (pasa a la siguiente).
   - Add-ons probados: HdHub va (.mkv y .m3u8) pero falla a ratos;
     PenguPlay pide sesión; Comet y Sootio piden debrid; Nuvio y
     Webstreamr, retirados; el filtro por género del add-on de TMDB da 504.
     Guía y VPN: `docs/operations/fuentes-online.md`.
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
