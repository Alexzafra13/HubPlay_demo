# Estado del proyecto

> Leer al empezar; actualizar al cerrar. Solo lo vivo (lo hecho está en
> el git log). Una línea por punto, máximo ~150 líneas.

Última actualización: **2026-12-14**.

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

1. Add-ons Stremio: hecho y en `main` (cómo funciona: `ARCHITECTURE.md` →
   `addons`). Inicio con Tendencias / Nuevos / Lo más visto y etiqueta
   local/online, ficha online, reproducir con paso a la siguiente fuente,
   Descubrir busca en los add-ons, Admin → Fuentes. Prowlarr/Torznab
   quitado (migración 063 borra los indexadores guardados, con sus claves);
   `torrentstream` sigue, apagado y sin uso en la web. Queda:
   - Probado con HdHub (2026-12-12): 12 enlaces .mkv, 1080p reproduce en
     ~5 s vía remux HLS. PenguPlay da un .mp4 de 3,5 MB (parece aviso, no
     la película). Comet y Sootio piden configurar un debrid. Nuvio y
     Webstreamr están retirados. Enlaces .m3u8 (por ruta o Content-Type)
     van por el proxy de listas `/addons/m3u8/{key}/…` y se envían las
     `behaviorHints.proxyHeaders.request`. Probado con HdHub en Origen
     (tt1375666): "CJ 720p/1080p" son .m3u8 con fMP4 servido como
     image/jpeg y reproducen en el navegador. Ningún add-on probado manda
     proxyHeaders aún (solo test). HdHub falla a ratos (lista vacía o 502
     del origen) y sus enlaces HubDrive 4K dan 200 sin rangos; el
     fallback los salta. PenguPlay pide iniciar sesión. El reproductor
     online usa los controles del local; el audio sale en el idioma de la
     app (o el de Ajustes) y si no está, en inglés; se puede cambiar de
     pista (en remux reabre la conversión donde iba). La barra va en
     tiempo de la película (duración por ffprobe); saltar a lo aún no
     convertido reabre la conversión en el keyframe anterior (~10 s hasta
     imagen en la demo). Mientras tanto no hay indicador de carga.
   - Inicio y Descubrir ocultan lo que no tiene fuente: se comprueba en
     segundo plano (una a la vez, 1 s de pausa: HdHub da listas vacías
     tras ráfagas) y se oculta con dos "no" separados ≥10 min; un add-on
     que falla cuenta como "nada" (Comet sin debrid da 403). Enlaces de
     relleno (el mismo para títulos distintos, p. ej. el signin.mp4 de
     PenguPlay) no cuentan ni se prueban. La ficha dice "Sin fuentes" y
     tiene selector de idioma del audio: las fuentes cuyo texto cita ese
     idioma se prueban antes (HdHub casi todo es hindi/inglés).
   - Textos online (título, sinopsis, póster; géneros en la ficha) en el
     idioma de la app vía TMDb (`?lang=`); sin clave de TMDb, en inglés.
     No probado en vivo (la demo no tiene clave de TMDb): probarlo en tu
     servidor. Los episodios de series siguen en inglés.
   - Listas de los add-ons (2026-12-13): cada catálogo de un add-on es
     una fila en Inicio ("Netflix · Películas"), pedida al verse, con
     "Ver todo" (páginas al bajar si el add-on las da, filtro por género).
     Probado en la demo con Streaming Catalogs (Netflix, HBO, Disney+,
     Prime, Apple; sin páginas), el add-on de TMDB (páginas sí; su filtro
     por género da 504 del propio add-on) e IMDB Catalogs (listas vacías:
     la fila se oculta). Con los tres salen 22 filas: falta poder ocultar
     y ordenar listas en Admin → Fuentes (hoy, orden de alta y del
     manifest). Tipos que no sean película o serie (anime de Kitsu,
     canales) no se listan: la ficha y el reproductor no los abren.
   - Auditoría (2026-12-14), arreglado: Descubrir ya no devuelve anime ni
     canales; un salto o cambio de audio para la conversión anterior de esa
     fuente (antes seguía hasta 5 min bajando el resto); si una fuente se
     cae, la siguiente sigue en el mismo punto; "Reintentar" pide la lista
     de fuentes otra vez (tras reiniciar el servidor las claves no valen);
     las fuentes sin usar en 6 h se olvidan y los pósters de hace más de
     30 días se borran al arrancar. Visto y bien: SSRF (IP validada al
     conectar), referencias .m3u8 firmadas, claves de los add-ons fuera de
     errores y logs, perfiles infantiles sin online.
   - CPU a tope con una peli 4K (2026-12-14): casi todo el 4K es HEVC y
     se recodifica a H.264; se hacía a 4K. Ahora se baja a 1080p como
     máximo (medido: el doble de rápido). Sin GPU ya no se recodifica de
     oficio: esas fuentes se saltan, las que dicen HEVC/x265/4K/2160p se
     prueban al final y, si solo quedan esas, el reproductor ofrece
     "Convertir igualmente (usa mucha CPU)". Con GPU, como antes;
     `disable_reencode: true` lo apaga del todo. Al recodificar sigue sin
     frenarse en pausa y el HDR sale sin tonemap (colores lavados).
   - Falta en el reproductor online: "Seguir viendo" (no guarda por dónde
     vas), subtítulos, botón "Reproducir" de una serie (hay que elegir
     episodio) e indicador de carga tras un salto.
   - "Lo más visto" es "Featured" de Cinemeta: no hay datos de lo más
     visto de verdad.
   - Torrents: se descartan. Con debrid (de pago; TorBox tiene plan gratis
     limitado) Torrentio/Comet dan enlaces http y funcionarían ya: sin
     probar. Add-ons de subtítulos: sin usar.
2. App de TV (`Hubplay_Demo_Android`): ya usa `year`/`series_year` y los
   episodios de amigos en "Seguir viendo" (fusionado el 2026-12-10, PR #74;
   el servidor, el 2026-12-11). Para trabajar en la app: pedir al empezar
   que añada ese repo (con permiso de escritura) y leer su
   `docs/memory/project-status.md`. En la nube hay que instalar SDK y
   Gradle (su §2; probado el 2026-12-10).
3. Seguir con el cristal líquido (en `main`; cómo está hecho en
   `ARCHITECTURE.md` → "Cristal líquido", reglas en `CONVENTIONS.md` →
   Frontend). Lo que queda con el aspecto viejo, por orden de cuánto se ve:
   1. Tablas y cajas internas de admin (usuarios, registros, EPG, canales
      sin guía, logos) con `bg-bg-card`.
   2. Diálogos de metadatos (identificar, editar, imágenes).
   3. Asistente de instalación y cambio de contraseña.
   4. `Input` (cajas planas), pestañas de TV en vivo y de la ficha.
   Hecho el 2026-12-11: parrilla de TV nueva (Inicio de TV en vivo): vista
   previa del programa en PC (sin hero), barra con días, categoría y "Ahora",
   títulos que se pegan al borde, flechas por la parrilla, acento turquesa;
   scroll a 60 fps en PC y móvil (~15 % de CPU con GPU emulada; la vieja,
   ~10 %). En móvil y tablet, selector Canales | Guía (se recuerda):
   "Canales" es una tarjeta por canal teñida con su color (con guía: lo que
   echa, lo que queda, lo siguiente; sin guía: grupo y calidad), los
   inestables marcados y los caídos plegados al final; la guía, con "Ahora"
   flotante. Auditada el 2026-12-14 con 422 canales reales (TDTChannels +
   iptv-org): en PC la parrilla va a 59 fps; en el móvil emulado
   cualquier página que se desplaza (Inicio también) va a ~8 fps por la
   barra de cristal sin GPU real: falta probarla en un móvil de verdad.
   Ideas: imágenes de programa
   (`icon_url`; el CSP solo deja `'self'`, hace falta un proxy en el
   servidor); "Explorar" (`?tab=explorar`) ya no tiene entrada en la UI
   (`LiveTvTopBar` solo lo usa su test): quitarlo o darle sitio.
   También: `Sheet` de admin de cristal CSS (flotante en PC);
   todos los desplegables con `GlassSelect`; el lienzo de cada `GlassMenu`
   se monta al acercar el ratón (tabla de usuarios en PC de 30 a 36 fps;
   Reproducción de admin, de 23 a 26; móvil igual, ~10); Ajustes con `GlassPanel flat` (sin desenfoque: con
   WebGL el scroll en PC bajaba de 35 a 5 fps; así queda igual que antes);
   el reproductor entero (controles, menús, hojas,
   "siguiente episodio", ayuda de teclado) con cristal CSS; medido con
   GPU emulada, sin diferencia fuera del ruido (26-40 % de CPU de
   Chromium antes y después).
   Rendimiento pendiente: probar en móvil y tele reales (el reproductor
   también); cargar el motor en diferido; al marcar un permiso en admin se repintan ~3 s
   los botones de cristal de la página (venía de antes).
   Después, elegir de "Pendientes abiertos" (los "Decidir" primero).
4. TV pública para España: el importador usa TDTChannels por defecto (solo
   emisiones oficiales; con su guía, sin mezclar) e iptv-org como opción
   aparte; el resto de países, iptv-org. Probado el 2026-12-12 desde fuera
   de España: TDTChannels 515 canales y 125 con guía; iptv-org 291 y 92.
   Ninguna trae Antena 3, Telecinco, laSexta ni Cuatro. Al importar
   cualquier M3U: si un canal viene en varias calidades solo entra la
   mejor (HD antes que SD), los distintos con el mismo nombre se numeran
   (Senado 1–8, +tdp 1–9) y se respeta el orden de la lista. De
   TDTChannels solo entra lo de España (fuera sus grupos internacionales
   salvo lo que se llama "… España"): 332 canales. El alta de biblioteca
   de admin ofrece las mismas listas por país, y tras importar canales se
   baja ya la guía si la biblioteca tiene alguna. Logos: sin el color de
   las iniciales detrás, los cuadrados llenan el hueco, el tinte de la
   tarjeta sale del logo y el número va junto al nombre. La lista del
   móvil ya no se sale de la pantalla con títulos largos (Safari hacía
   zoom al hacer scroll; lo cubre un e2e a 390 px). Auditado el
   2026-12-14 con las listas reales: TDTChannels 515 → 332 (181
   internacionales fuera, 2 SD con HD), guía en 103 canales; sin fallos.
   Los canales con varias opciones salen numerados: unos son salas
   distintas (Senado 1–8) y otros espejos del mismo canal (Alcarria TV
   1–2); TDTChannels no los distingue ni en su JSON. Con TDTChannels e
   iptv-org a la vez, los canales salen dos veces (una por biblioteca). EnerGeek Retro/Fan:
   TDTChannels los da como de España, sin etiqueta de idioma y con una
   sola pista de audio; no se sabe si el doblaje es latino.
   Buscador: en el móvil ocupa la barra de arriba con "Cancelar" (antes
   tapaba el logo); antes de escribir, búsquedas recientes (en este
   navegador) y lo más visto en filas, en vez de tres carruseles que
   repetían Inicio. En Películas y Series la lupa es la de arriba y
   filtra la rejilla de la página (`?q=`).
5. Cuando se pruebe la imagen nueva en un servidor real: orden de canales
   tras "Actualizar canales", admin en el móvil, invitar a un amigo, QR
   de emparejado (escanear desde /link no podía funcionar hasta el
   2026-12-14: la cabecera prohibía la cámara y la CSP el lector de QR de
   Safari; probado con cámara simulada), saltos y pausas largas, series de amigos, y
   transcode/IPTV con ffmpeg 8.1 (Alpine 3.24, sin probar con vídeo real),
   películas sin match en TMDb (ahora se ven con nombre limpio, p. ej.
   "Dune Part Two", y no el del fichero; las ya escaneadas se limpian en
   el siguiente escaneo), carpetas con `[tmdbid-N]`, series que TMDb
   renombra al idioma (ya no se duplican al llegar un episodio nuevo; las
   duplicadas de antes hay que borrarlas a mano), cuánto tarda la indexación de keyframes tras escanear una biblioteca
   grande (lee cada fichero entero, de uno en uno), el login desde iPhone
   con autorrelleno, Películas con el selector Películas | Colecciones y la
   lupa (búsqueda en la sección) con sagas reales, y
   `docker exec -it hubplay hubplay reset-password <usuario>` (la imagen
   fija `HUBPLAY_CONFIG`; no probado dentro de Docker).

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
- Release: `darwin-amd64` se compila en Linux (los Macs de GitHub a veces
  no se asignan); el instalador de Windows descomprime con 7z.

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
