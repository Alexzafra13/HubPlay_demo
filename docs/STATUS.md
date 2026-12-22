# Estado del proyecto

> Leer al empezar; actualizar al cerrar. Solo lo vivo (lo hecho está en
> el git log). Una línea por punto, máximo ~150 líneas.

Última actualización: **2026-12-22**.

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

**Fallos de la revisión del 2026-12-22 (sin arreglar; comprobados con
pruebas o leyendo el código), por orden:**
- Online: si la fuente corta a mitad, ffmpeg cierra la lista como si la
  película hubiera acabado (sale 0): la web guarda y pasa al siguiente
  episodio. Si se queda muda, espera infinita (`rangeReader` sin
  reintento ni límite; la web solo vigila hasta el primer fotograma).
- Online: `addon-transcode` guarda la película entera (al doble de
  velocidad, también en pausa) sin mirar el disco: un 4K por debrid puede
  llenar el del sistema. Con torrent ocupa el doble.
- HubPlay TV: con pocas películas (una saga), al agotarlas repite la
  misma el resto del día (`pickMovie`: `LastShown` solo tiene el día).
- HubPlay TV: un día generado sin contenido se queda vacío hoy y mañana
  aunque luego lo haya; editar el canal no lo rehace.
- Torrents: cerrar el reproductor no suelta el torrent (`StopHLS` pasa la
  clave de la fuente, no el infohash; en directo ni se llama).
- Descargas: el espacio se mira en el disco del sistema y no en el de la
  biblioteca; "ya está en la biblioteca" sale tras bajarla entera; una que
  falló al mover deja sus GB al quitarla o a los 10 min; un reinicio
  pierde la cola.
- Debrid: cada petición vuelve a pasar por el enlace del add-on (10 veces
  en un salto): recordar la dirección final.
- App de TV: `/addons/play` decide como si fuera un navegador: descarta
  HEVC/4K y deja el sonido en estéreo aunque la tele pueda con ello.
- Misma cuenta en dos aparatos con el mismo canal convertido: cerrar uno
  corta el otro (`StopSessionsByItem`).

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
   - Online y torrents: lo de la lista "Probar" del punto 2.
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
2. **Online y torrents (add-ons Stremio).** Cómo está hecho:
   `ARCHITECTURE.md` → `addons` y `torrentstream`; para el operador:
   `docs/operations/fuentes-online.md` (debrid, torrents, descargas,
   bloqueos de la operadora, velocidad).
   - **Funciona** (probado en el servidor el 2026-12-21): Inicio, Descubrir
     y fichas online con textos de TMDb; reproducir desde Torrentio con o
     sin debrid; solo fuentes con tu idioma confirmado (si no hay, pasa
     sola a otros idiomas y lo dice); "Seguir viendo" y siguiente
     episodio; descargar a la biblioteca (`Título (Año) [tmdbid-N]`, cola
     de 2, progreso en la barra de arriba, "Reintentar" si falla al mover);
     add-on caído: motivo, reintentos y estado en Admin → Fuentes.
   - **Probar**: comprobación antes de descargar (resolución y audio
     reales), indicador de puerto y subida en Admin → Fuentes, paso solo a
     otros idiomas, arranque y saltos de un torrent. En el servidor falta
     publicar `42069` TCP/UDP en su compose y abrirlo en el router.
   - **Pendiente**: subtítulos (add-on OpenSubtitles); descargar temporada
     entera y enlaces debrid; búfer limitado al ver un torrent (hoy baja el
     fichero entero, llena el disco); recordar la fuente que funcionó;
     ocultar/ordenar listas en Admin → Fuentes; al recodificar no se frena
     en pausa y el HDR sale sin tonemap; fuentes sin rangos con el moov al
     final fallan.
   - Add-ons probados: HdHub va a ratos; PenguPlay pide sesión; Comet y
     Sootio piden debrid. Bloqueo de Torrentio en horario de fútbol: VPN o
     IPv6 (guía §4).
3. **HubPlay TV: canales con la biblioteca (diseño 2026-12-21, en curso).**
   Inspirado en ErsatzTV/dizqueTV/Tunarr. Decidido con el usuario:
   - Como la tele: sigue aunque nadie mire; al entrar se pilla a mitad.
     Cada día distinto aunque el contenido elegido sea el mismo.
   - Solo el admin crea canales (Admin → HubPlay TV); los ven todos en TV
     en vivo (grupo "HubPlay TV"). La edad no le importa al usuario: sin
     filtrar canales por perfil.
   - Asistente de 3 pasos: plantilla (Cine: 15:00 y 22:00 estreno;
     Series: maratón mañana, tarde; Generalista; Temático; Infantil),
     contenido (bibliotecas, géneros, sagas, series, a mano; excluir) y 4
     ajustes (avanzar capítulos o sueltos, no repetir en 7/14/30 días,
     empezar en punto, nombre/número/color/logo). Semana de muestra antes
     de guardar. Logo generado (marca HubPlay + nombre y color) o subido.
   - Sin proceso de fondo: el día se genera la primera vez que se pide
     (guía o entrar) y se guarda (todos ven lo mismo; recuerda capítulo
     de cada serie y películas emitidas). ffmpeg solo al mirar, desde el
     segundo que toca; al acabar, el reproductor pide lo siguiente. Ver la
     tele no marca como visto salvo verlo entero.
   - Grafismo dibujado encima del vídeo (no quemado con ffmpeg, que obliga
     a recodificar): mosca del canal y reloj; rótulo con el logo de la
     película (clearlogo) y la hora "22:00"; promos en los huecos ("Esta
     noche": fondo en movimiento, logo, hora; tráiler si hay); cortinilla
     del canal. Sin "Ver desde el principio": es un canal.
   - Fases: 1 motor (modelo, plantillas, generar día, "qué echan ahora",
     tests) → 2 ver (TV en vivo, arranque a mitad, encadenar, mosca,
     reloj y rótulos) → 3 panel de admin → 4 guía, promos, logos → 5 app
     de TV. Hecho: fase 1 (`internal/hubtv`, tablas 065, API
     `/hubtv/*` y `/admin/hubtv/*`; ver `ARCHITECTURE.md` → `hubtv`). Sin
     Fase 2 hecha (web,
     `components/hubtv`), tras probarlo el usuario (2026-12-21): los
     canales van como uno más en la lista y la guía de TV en vivo
     (`pages/liveTv/hubtvChannels.ts`: id `hubtv:…`, logo el mando de
     HubPlay, su guía de 24 h; sin zapping con los IPTV). Pantalla de
     tele (`TVScreen`): solo el vídeo y la mosca con el logo de HubPlay
     TV arriba a la izquierda; al tocar, cerrar (arriba a la derecha), qué
     echan, sonido y pantalla completa (no se adelanta). "A continuación",
     arriba a la derecha (`NextBanner`), también sobre los tráileres. Los
     tamaños grandes van con la variante `big:` (ancho y alto). Solo se anuncia la película que viene (logo y hora, en
     los últimos 3 min); continuidad en los huecos. Sin progreso.
     Cortinilla (`Ident`) al entrar, al acabar cada programa y al cambiar
     de canal: logo animado sobre el color del canal, como mínimo 2,5 s y
     hasta que el vídeo se ve (tapa el negro mientras el servidor prepara
     lo siguiente). Zapping entre canales de HubPlay TV con ↑/↓ o
     deslizando en vertical. Contenido del asistente: un buscador para
     géneros, sagas y series (estas en el servidor al escribir), pocas
     sugerencias y lo elegido arriba.
     Fase 3 hecha: Admin → HubPlay TV (`pages/admin/HubTVAdmin.tsx`,
     `components/admin/hubtv`): lista con encender/apagar, editar y
     borrar; asistente de 3 pasos (plantilla, contenido: toda la
     biblioteca o bibliotecas, géneros, sagas y series; ajustes) con la
     semana de muestra antes de guardar. Promos en los huecos
     (2026-12-22, `ContinuityScreen`, `PromoTrailer`): lo que viene y las
     películas de las 12 h siguientes, con su tráiler una vez cada uno (en
     silencio, con botón de sonido; si no se puede ver, la imagen). Los
     huecos antes de la hora en punto ya no son de 35 min de media en un
     canal de solo películas: el generador elige las que encajan
     (`packing`). Tráileres de estrenos (opción `trailers`, puesta en
     los canales de cine): pausa de 4 min entre películas y, en los
     huecos, lo de cartelera y próximamente de TMDb con tráiler en el
     idioma de la app (`premieres.go`). Sin probar con TMDb real (aquí no
     hay clave): el log "hubtv premieres" dice cuántos salen. Grafismo de cadena
     (2026-12-22): cortinilla animada con la sintonía del usuario (hecha
     con Suno, `web/public/hubtv/`: entera para las citas, corte de 3 s
     entre programas, nada al entrar o hacer zapping), citas con nombre
     ("Cine de noche"; `Session` en las plantillas) presentadas en los
     últimos 9 s del hueco, y cartel "Esta noche en…" (`TonightBoard`).
     Pueden llegar más músicas (fondo del cartel, otros canales).
     Van delante del 1 como 0-1, 0-2… (`hubtvNumber`). No marcan
     nada como visto: decidido, el canal es independiente.
     Revisión (2026-12-22): arreglados 5 fallos (fichero borrado, sin
     señal, reloj del PC mal, app escondida, sin acceso a la biblioteca).
     Pendiente, por orden: lista de canales sobre el vídeo (ahora y
     después); huecos más cortos en canales de series (con capítulos de 45
     min, 20 min de media y hasta 43: encajar como `packing`); subtítulos
     solos si no hay audio en tu idioma; marca y color por canal; "A
     continuación" en los créditos; volumen igualado (oírlo antes en la
     tele). Detalles: la web se come los primeros segundos al encadenar;
     avisar de que editar cuenta desde mañana y "Rehacer desde ahora";
     números de canal repetidos; "T1 · E2" en inglés; misma película en
     dos canales el mismo día.
4. **App de TV** (`Hubplay_Demo_Android`, en su main):
   HubPlay TV está completo (canales, cortinilla con sintonía, logo, "A
   continuación", cartel y tráileres en los huecos), **sin probar en la
   tele**: lo siguiente es probarlo (lista en sus notas). Al empezar, pedir que se añada ese repo (con
   escritura) y leer su `docs/memory/project-status.md`. En la nube hay
   que instalar SDK y Gradle (su §2).
5. **Cristal líquido** (cómo está hecho: `ARCHITECTURE.md`; reglas:
   `CONVENTIONS.md` → Frontend). Queda con el aspecto viejo, de más a menos
   visible: tablas y cajas internas de admin (`bg-bg-card`), diálogos de
   metadatos, asistente de instalación y cambio de contraseña, `Input` y
   pestañas de TV en vivo y de la ficha. Pendiente: cargar el motor en
   diferido; al marcar un permiso en admin se repintan ~3 s los botones.
   Ideas: imágenes de programa en la guía (`icon_url`, necesita proxy por
   la CSP); "Explorar" (`?tab=explorar`) ya no tiene entrada: quitarlo o
   darle sitio.
6. **TV pública.** Ninguna lista trae Antena 3, Telecinco, laSexta ni
   Cuatro. Los canales con varias opciones salen numerados: unos son salas
   (Senado 1–8) y otros espejos (Alcarria TV 1–2), y TDTChannels no los
   distingue. Con TDTChannels e iptv-org a la vez, cada canal sale dos
   veces. EnerGeek Retro/Fan: no se sabe si el doblaje es latino.

7. **Listas IPTV propias (2026-12-22):** M3U (por URL o subiendo el
   archivo), Xtream Codes y HDHomeRun en "Agregar biblioteca", en la lista
   personal de un usuario y al editar. User-Agent y Referer por canal si la
   lista los trae, o un User-Agent para toda la biblioteca.
   Probado con servidores simulados; **falta con una cuenta y un
   sintonizador reales**. Pendiente: películas y series de Xtream (hoy
   solo se importan los canales); al cambiar la clave de Xtream cambian
   las URLs y se pierden logos y guías puestos a mano por canal.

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
