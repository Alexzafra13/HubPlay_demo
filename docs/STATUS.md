# Estado del proyecto

> Leer al empezar; actualizar al cerrar. Solo lo vivo (lo hecho está en
> el git log). Una línea por punto, máximo ~150 líneas.

Última actualización: **2026-12-23**.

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
(SQLite; CI también Postgres 16). Cada push a `main` publica la imagen `ghcr.io/alexzafra13/hubplay_demo:latest`;
un servidor ya instalado no cambia hasta que se actualiza (ver abajo).

## Próxima sesión

**Auditoría por bloques** (2026-12-22). En `main`: repaso general, bloque 1
(conversión, "Seguir viendo", reproductor), 2 (usuarios, permisos y
subidas), 3 (escáner, metadatos y base de datos) y 4 (resto de IPTV y
federación), 5 (web de admin) y 6 (app de TV, repo `Hubplay_Demo_Android`).

**Ahora: instalar y probar**, con Claude Code en el PC del usuario. Los
pasos (servidor, app por adb, lista de pruebas y qué guardar si falla)
están en el §0 de `docs/memory/project-status.md` del repo de la app; lo
del servidor y la web, en la lista de abajo y el punto 1.

Primera prueba en la tele (2026-12-23), arreglado y en `main` de los dos
repos, **sin probar** (actualizar servidor y app a la vez):
- "A continuación" sale la última media hora (salía 3 min).
- Las películas de los canales se cortan 10 s después de empezar los
  créditos. El servidor los busca tras el primer escaneo, en segundo plano
  (la primera vez, horas con una biblioteca grande): log "credits detection
  done" (`looked`, `found`). La parrilla de hoy no cambia; se nota desde el
  día siguiente. Mirar que ninguna corte antes del final: si pasa, apuntar
  el título. Créditos sobre imagen o de colores no se detectan y salen
  enteros. Los episodios siguen enteros (sus créditos ya se conocen,
  `episode_segments`: decidir si también se cortan).
- Un tráiler solo se ve si cabe entero, y uno colgado se quita a los 6 s
  (se quedaba la pantalla gris).

También en `main` de los dos repos, **sin probar en la tele ni con YouTube**:
(Probado el 2026-12-23 en Chrome con el servidor real, películas de 4 min y
un YouTube simulado: corte en los créditos, las dos pausas y la película
siguiente a su hora. Falta la app en la tele y YouTube y TMDb de verdad.)
- Pausa entre películas elegible en cada canal (Admin → HubPlay TV →
  Ajustes): sin pausa, corta (3 min, el tráiler de la siguiente) o como en
  el cine (8 min: estrenos de TMDb y al final el de la siguiente). HubPlay
  Cine y los canales de cine ya creados la llevan de cine sin tocar nada; se
  nota desde el día siguiente. Mirar que los tráileres no salgan cortados.
- La conversión se detiene con 5 min de adelanto, y quienes ven el mismo
  canal comparten una. Probado con el servidor real y dos usuarios; falta
  con dos aparatos de verdad (tele y móvil) y con conversión por gráfica.
- Entrar a un canal a mitad de película podía dar error al convertir (el
  salto se tomaba por una avería de ffmpeg). Arreglado.

**Después**, por orden: lo que falle al probar; encadenar temporadas; el menú de
calidad; apagar sin esperar 30 s; igualar "visto" (app 95 %, servidor
90 %); Dependabot; partir ficheros grandes de la app; podar este fichero.

Las tres decisiones del 2026-12-22, hechas en la rama
`claude/intelligent-lovelace-z802hn`, **sin PR todavía**. Probadas con dos
servidores reales actualizados desde la versión de `main`:
- Ajustes del sistema, fuentes y canales de HubPlay TV: solo el propietario
  (los demás admins dejan de ver esas secciones, "Red y acceso" incluida).
- Los canales `rtmp`/`rtsp`/`udp` no se importan y al actualizar la lista se
  dice cuántos se han saltado.
- Fuera las peticiones de emparejamiento (migración 069): quedan los enlaces
  de invitación. La campana avisa a quien invitó cuando su amigo se conecta.

Lo que nota quien lo usa, por probar en el servidor:
- La web ya dice qué sabe reproducir: HEVC sin convertir donde se pueda, y
  5.1. Tele y navegador con la misma cuenta no comparten conversión.
- Anime en 10 bits convertido se ve (salía H.264 que nadie lee); el cine a
  24 fps ya no da tirones al convertir; subtítulos ASS con apóstrofo en la
  ruta.
- Un MP4 con dos idiomas deja elegir; Opus ya no sale mudo.
- Salir en los créditos (90 %) marca visto y ofrece el siguiente episodio;
  "A continuación" funciona en Postgres; quitar visto no quita el favorito.
- Dos aparatos con el mismo título online: cerrar uno no corta al otro.
- Al cerrar el reproductor se guarda dónde ibas (se perdían hasta 10 s en
  la biblioteca y 15 s en online).
- Una lista M3U que llega vacía ya no borra los canales.
- Subir archivos funciona (daba error 500 siempre). El permiso y el espacio
  se dan en Admin → Usuarios → menú → "Subidas"; el propietario no tiene tope.
- "Seguir viendo", favoritos, sagas y estudios ya no enseñan lo de una
  biblioteca que se dejó de compartir ni lo que pasa del límite de edad.
- Un segundo admin ya no puede borrar, bloquear ni cambiar la clave al
  propietario ni a otros admins, y cambiar carátulas pide su permiso.
- Desactivar una cuenta o cambiarle la clave echa también a sus perfiles.
- El límite de edad de un perfil funciona: ninguna película tenía
  clasificación y no veía nada. La rellena el siguiente escaneo (una
  petición a TMDb por título: el primero tarda más).
- Lo borrado del disco deja de salir (vuelve si vuelve el fichero).
  Renombrar o mover conserva progreso y favoritos; si el nombre nuevo dice
  otra película, se identifica de nuevo.
- "Actualizar metadatos" no pierde carátulas si TMDb falla y respeta las
  puestas a mano. "Identificar" una serie rehace también sus episodios.
- "Saltar intro" ya no se salta la escena de antes de la cabecera.
- "Porque viste…" vuelve a salir (daba error 500 desde el bloque 2).
- Una serie sin empezar arranca en la temporada 1, no en Especiales.
- TV en directo: la guía de una biblioteca no mezcla la de otra ni repite
  programas; un canal que falla un rato no se queda marcado como caído.
- Servidores amigos (actualizar los dos): se ve la biblioteca entera (a la
  segunda visita salían solo 50 títulos), se puede saltar a cualquier punto
  del vídeo, y un amigo desconectado puede volver (hay que desconectarlo
  en los dos lados y compartir de nuevo).

- Panel de admin: cada admin ve solo las secciones que puede usar; los
  fallos al cambiar algo se ven; Registros enseña lo de todos los módulos;
  editar una biblioteca ya no pierde sus demás carpetas; la web en inglés
  ya no sale medio en español.

Camino a 1.0: `docs/ROADMAP.md` → "Versión 1.0".

1. **Probar en el servidor real.** La imagen de `main` ya lo trae todo;
   desde la nube no se puede comprobar:
   - Fichas: tráiler solo en el idioma de la app (los guardados en inglés
     siguen hasta actualizar metadatos); portada 16:9 en el móvil; textos
     secundarios en blanco translúcido; saga con "Continuar/Siguiente".
   - Títulos: el siguiente escaneo pone el de TMDb a las 184 películas que
     tenían el nombre del fichero (log: "item title changed" / "failed to
     complete item").
   - Identificación: se puntúa título y año; si nada convence queda sin
     identificar ("no confident TMDB match"). Las ya mal emparejadas se
     corrigen con "Identificar".
   - Online y torrents: lo de la lista "Probar" del punto 2.
   - Segunda tanda (2026-12-22): reiniciar con una descarga a medias y ver
     que sigue; saltar en una fuente de debrid (más rápido); el mismo
     título convertido en dos aparatos y cerrar uno; un canal de HubPlay TV
     creado sin contenido arranca al añadirlo.
   - Cortes y disco (2026-12-22): una película online que se corta sigue
     sola o pasa a otra fuente donde iba, nunca "termina"; en pausa la
     carpeta `addon-transcode` deja de crecer a los ~10 min por delante.
     En el log: "la fuente se cortó a mitad".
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
3. **HubPlay TV: canales con la biblioteca.** Hecho en servidor y web
   (motor, ver, admin, promos y tráileres, cortinilla con sintonía); cómo
   está hecho: `ARCHITECTURE.md` → `hubtv`.
   - Decidido con el usuario: como la tele (sigue aunque nadie mire, se
     pilla a mitad, no se adelanta); solo el admin crea canales y los ven
     todos, sin filtro por edad; ver un canal no marca nada como visto ni
     deja progreso; sin zapping con los IPTV; el grafismo se dibuja encima
     del vídeo, no se quema con ffmpeg; van delante del 1 como 0-1, 0-2…
   - **Probar**: tráileres de estrenos con TMDb real (en la nube no hay
     clave): el log "hubtv premieres" dice cuántos salen.
   - **Pendiente**, por orden: lista de canales sobre el vídeo (ahora y
     después); huecos más cortos en canales de series (con capítulos de 45
     min, 20 min de media y hasta 43: encajar como `packing`); subtítulos
     solos si no hay audio en tu idioma; marca y color por canal; "A
     continuación" en los créditos; volumen igualado (oírlo antes en la
     tele); más músicas. Detalles: la web se come los primeros segundos al
     encadenar; avisar de que editar cuenta desde mañana y "Rehacer desde
     ahora"; números de canal repetidos; "T1 · E2" en inglés; misma
     película en dos canales el mismo día.
4. **App de TV** (`Hubplay_Demo_Android`):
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

Claridad, lo siguiente si se sigue por ahí (funciona, sin prisa):
- Funciones largas: `run()` de `cmd/hubplay` (351 líneas),
  `BuildFFmpegArgs` (235), `mountAdminSystem` (228), `ContinueWatching`,
  `runRefreshEPG`, `mkvCues`, `ItemRepository.List`.
- Web cerca de 600: `VideoPlayer`, `FolderBrowser` (subidas),
  `ItemDetail`. `liquid-glass` es copiado: no tocar.
- 35 `time.Sleep` en tests (la convención pide no usarlos).
- `TestValidatePeerURL_AcceptsPublicHTTPS` necesita DNS: falla en la nube,
  pasa en CI.

## Dependencias

- TypeScript se queda en 6.0: typescript-eslint aún no admite TS 7.
- 4 avisos moderados de glob/minimatch dentro de `workbox-build` (solo
  build); se van cuando workbox suba glob.
- PRs de Dependabot abiertos a 2026-12-22: #568 (Go, en verde: se puede
  unir); #567 (19 paquetes web) fallaba porque el jsdom nuevo trae su
  `matchMedia`: arreglado en `test/setup.ts`, actualizarlo cuando esto esté
  en `main`; #561, #562 y #563 (acciones de GitHub) fallan en `sqlc drift
  guard`, que no tocan: son del 14 de diciembre, relanzarlos sobre `main`.
- Release: los dos de macOS se compilan en Linux (los Macs de GitHub a
  menudo no se asignaban y cancelaban la release); el instalador de
  Windows descomprime con 7z.

## Pendientes abiertos

Los heredados de audits antiguos están sin verificar.

**Reproducción e IPTV**
- El menú de calidad no baja la calidad si el vídeo se sirve copiado: todas
  las variantes son la misma copia.
- En el último episodio de una temporada no se encadena la siguiente.
- Descarga de imágenes: resuelve y luego conecta (DNS rebinding); con
  `HTTP(S)_PROXY` el dialer vería la IP del proxy. Decidir.
- Upstream IPTV finito que ffmpeg procesa entero → 502.
- IPTV con QSV no fija `-b:v`: desde ffmpeg 7 eso es CQP, no VBR.
- Un nombre de canal con coma se corta (se toma lo de tras la última).
- Tests que faltan: trickplay TryLock.

**Biblioteca**
- Carpeta vaciada del todo: sus items no pasan a "no disponible" (a
  sabiendas: no se distingue de un NAS desmontado).
- `enrichIfMissing` reconsulta TMDb en cada escaneo (lo amortigua la caché).
- Mover un fichero a otra biblioteca sí crea un título nuevo.
- Un fichero con dos episodios (`S01E01E02`) cuenta solo como el primero;
  dos calidades de la misma película salen como dos películas.
- Dos carpetas que TMDb reconoce como la misma serie: la segunda se queda
  con el nombre de su carpeta (choca con el índice único).

**Auth**
- Un perfil sin PIN puede cambiar al titular si este no tiene PIN: avisar
  en la UI.
- El usuario se lee dos veces por request mutante.
- Cambiar de perfil abre otra sesión sin cerrar la anterior: con el tope de
  10 puede echar a un aparato. Decidir con la app de TV.

**Federación**
- Fallos de auth entre servidores solo van al log (F-7).
- `advertised_url` se fía de `X-Forwarded-Host` (F-11). `aud` multivaluado
  (F-12). La URL del amigo se comprueba y luego se conecta (DNS rebinding).
- Quien es desconectado no se entera: sigue viendo al amigo como conectado
  hasta que lo desconecta también. Avisarle o detectarlo por el 401.

**Torrent**
- Dos pestañas del mismo navegador con el mismo título cuentan como un
  aparato: cerrar una corta la otra.
- El reaper del torrent puede
  adelantarse al del VOD (T-6).
- Dos torrents con el mismo `Name` comparten carpeta temporal.
- `DownloadAll` baja también basura; una copia a medias deja ficheros.

**Subidas**
- Borrar un fichero subido no devuelve su espacio a quien lo subió.
- Un reinicio justo al acabar de subir pierde esa subida (el espacio vuelve
  a las 24 h).
- La web no avisa del nombre saneado (`Ocean's` → `Ocean_s`).
- El historial y el aviso de fin llevan la ruta absoluta del servidor.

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
- TV en directo: "canal anterior" falla con el canal fuera del filtro.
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
