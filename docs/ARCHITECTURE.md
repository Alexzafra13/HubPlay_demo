# Arquitectura

Mapa de cómo funciona HubPlay **hoy**. Si algo de aquí no coincide con el
código, manda el código y se corrige este fichero. El detalle fino vive en
el propio código (doc-comments) y en `docs/reference/` para las dos piezas
más complejas.

## En una frase

Un binario Go que sirve una API REST (`/api/v1`) y la web React embebida;
guarda todo en SQLite (o Postgres) y usa ffmpeg/ffprobe como procesos
externos. Clientes: la web y la app de TV Kotlin
(`Alexzafra13/Hubplay_Demo_Android`).

## Arranque y ciclo de vida (`cmd/hubplay/`)

`main.go` cablea a mano (sin framework de DI), en fases:
foundation (config, logger, clock) → DB (abrir + migrar, copia previa) →
infra (event bus, keystore, métricas) → servicios y módulos → HTTP.
Apagado en tres fases: workers → drenar HTTP (3 s, y se cancela lo que siga abierto) → servicios en orden LIFO.
Los `build_*.go` agrupan el cableado por área (BD, federación, streaming,
subidas). `hubplay reset-password <usuario>` (`reset_password.go`) es el único
subcomando: abre config y BD sin levantar el servidor y nunca crea una BD
nueva. La imagen fija `HUBPLAY_CONFIG=/config/hubplay.yaml` para que sirva
sin `--config` dentro del contenedor.

## Capas

```
HTTP (chi)  internal/api            middleware global + mount_*.go por área
  └ handlers internal/api/handlers/* thin: parsean, llaman al servicio, responden
      └ servicios  internal/<feature>  lógica (auth, library, stream, iptv, federation…)
          └ repos    internal/db          wrappers finos sobre código sqlc
              └ SQLite / Postgres
```

- Respuestas JSON siempre con sobre `{"data": …}` / `{"error": {code, message}}`.
  Errores de servicio = `domain.AppError` / sentinels de `internal/domain`
  (`errors.Is`), traducidos a HTTP en un único sitio.
- Spec de la API: `internal/api/handlers/system/openapi.yaml`, embebida y
  servida en `GET /api/v1/openapi.yaml`. Un test (`openapi_drift_test.go`)
  falla si una ruta del router no está en la spec. La app de TV se apoya
  en ella.
- Tiempo real: **SSE**. La web abre una sola conexión por pestaña
  (`/api/v1/events`: avisos del servidor y propios); la app de TV,
  `/api/v1/me/events` (solo los propios). Alimentado por el bus interno `internal/event`.

## Middleware HTTP (`internal/api/router.go`)

En orden: IP del cliente (solo se fía de `X-Forwarded-For` si el proxy
está en `server.trusted_proxies`) → limpieza de `X-Forwarded-Proto` de
peers no fiables → request id → log → recoverer propio (slog + métrica) →
cabeceras de seguridad → métricas → CORS (estáticos del YAML + dinámicos
de BD, comparación exacta) → CSRF (doble cookie, solo si la petición trae
cookie de sesión) → gzip (`compress.go`: solo JSON, JS, CSS, SVG, HTML y
wasm; vídeo, imágenes, listas HLS, SSE y trozos `Range` salen tal cual, y
no es el de chi porque aquel quita el `sendfile` al vídeo). Dentro de `/api/v1`, el grupo protegido añade auth JWT
y `EnforcePasswordChange`.

`/metrics` (Prometheus) fuera de `/api/v1`; `/debug/pprof` solo con
`observability.metrics_token`.

## Módulos

| Paquete | Qué hace |
|---|---|
| `auth` | Login (bcrypt + rate-limit por IP y usuario@IP), access JWT HS256 con `kid` (claves en BD, rotables: `keystore.go`) + refresh opaco rotado en cada uso con detección de reutilización. Perfiles con PIN ("¿Quién está viendo?"). Emparejado de TV por código RFC 8628 (`device.go`). El access token lleva `sid` (sesión) y el rol se relee de BD en cada request |
| `user` | CRUD de usuarios, rol, admin principal (inmutable), permisos (`can_upload` con su espacio…), acceso por biblioteca |
| `library`, `scanner` | Bibliotecas, escaneo de carpetas (pelis/series, jerarquía de series por estructura de directorios), watcher, scheduler, refresco de imágenes. Un fichero se reconoce por su ruta y, si se movió, por su huella (tamaño + primeros 64 KB); si es anterior a su alta y mide lo mismo, ni se abre; lo que falta en disco se oculta (`is_available`), no se borra |
| `provider` | Metadatos e imágenes: TMDb y Fanart, detrás de una interfaz con registro. El orden de las imágenes lo pone el `Manager`: primero el idioma (`imageLangScore`), luego la nota de cada proveedor. La build oficial puede traer claves de proyecto (`-ldflags`, secretos `TMDB_API_KEY`/`FANART_API_KEY`); la del admin manda |
| `imaging`, `blurhash` | Miniaturas, blurhash, paleta de colores, trickplay; descarga SSRF-safe y guarda anti decompression-bomb |
| `probe` | Wrapper de ffprobe |
| `stream` | Decisión DirectPlay / DirectStream (remux) / Transcode según las capacidades del cliente (`X-Hubplay-Client-Capabilities`), que van en la clave de la sesión y en `?caps=` de cada segmento: dos aparatos distintos no comparten conversión, salvo con `?shared=1` (canales de HubPlay TV), donde quienes pidan la misma calidad, audio y capacidades comparten un ffmpeg, sean o no el mismo usuario (cada uno pasa antes por la comprobación de acceso, `Manager.Watching`; se para al irse el último); sesiones HLS con ffmpeg, que se detiene al llevar 5 min de adelanto y sigue al acercarse el reproductor (`pace.go`; en Windows no); **remux por segmentos** sobre índice de keyframes (`keyframes.go`, `segplan.go`, `remux.go`); aceleración HW (VAAPI/NVENC/QSV). Detalle: `docs/reference/streaming.md` |
| `iptv` | Listas públicas por país (`public.go`: España, TDTChannels por defecto y aparte Pluto TV, Samsung TV Plus —filtradas a lo que está en español— e iptv-org; cada lista engancha sus guías del catálogo; con varias a la vez, `public_lineup.go` las ordena, da a cada una su tramo de números y quita al leer los canales repetidos), fuentes propias por biblioteca (`source_type`: `m3u`; `m3u_file`, la lista subida, en gzip en `library_playlists`; `xtream`, por `player_api.php` o su lista m3u_plus, con la guía de la cuenta deducida al vuelo; `hdhomerun`, por `lineup.json`, sin prober porque ocuparía los receptores y con su IP de la LAN permitida solo para sus canales; `source.go`), User-Agent y Referer por canal desde la lista (`headers.go`; llegan al proxy y a ffmpeg por el contexto), import reconciliando ids para no perder orden/favoritos, EPG XMLTV, orden de canales (usuario/admin/presets por país; con `joint`, la posición guardada cuenta entre todas las listas: `all_lists.go`), proxy con URLs firmadas HMAC (la IP del upstream se valida al conectar, en el `Control` del dialer), transmux ffmpeg, prober de salud, logos y fotos de programas por nuestro origen (`logo_cache.go`; las fotos se borran a los dos días) |
| `federation` | Servidores amigos: identidad Ed25519, emparejado por enlace de invitación (`invite_link.go`), JWT entre servidores, compartir bibliotecas, proxy de catálogo/pósters/streaming (`/peer/*` en el origen, `/me/peers/*` en el consumidor). El catálogo se pide siempre en vivo; `federation_item_cache` guarda las páginas vistas y solo se enseña si el amigo no contesta. El HLS de un amigo y el local comparten `handlers/hls_session.go`. Lo que manda un amigo se reenvía con tipo de contenido inerte. Rate-limit por amigo, salvo manifests/segmentos de una sesión ya creada. Detalle: `docs/reference/federation.md` |
| `addons` | Cliente genérico del protocolo Stremio: catálogos, fichas y fuentes online. Detalle abajo |
| `hubtv` | HubPlay TV: canales de TV hechos con la biblioteca. Detalle abajo |
| `torrentstream` | Motor BitTorrent, descargas y conversión a HLS de cualquier URL (`VODTransmux`). Detalle abajo |
| `upload` | Subidas resumibles (tus) a una biblioteca: reserva espacio al empezar, llega a `staging/<usuario>/<subida>/`, se valida con ffprobe y se mueve sin pisar nada; un barrido cancela las abandonadas a las 24 h y devuelve su espacio |
| `notification`, `audit` | Bandeja de notificaciones genérica; registro de auditoría |
| `retention` | Barrido diario de tablas que solo crecen (EPG, auditoría federación, lo visto por cada persona, códigos de emparejado) |
| `discovery`, `mdns` | Descubrimiento en LAN: broadcast UDP (atraviesa Docker) + mDNS |
| `updates` | Comprueba GitHub Releases |
| `nowplaying` | En memoria: quién ve qué sin pasar por ffmpeg (fichero original, canales, amigos, add-ons), para "Reproduciendo ahora"; caduca a los 35 s sin avisos. `Recorder` lo mira cada 15 s junto a las sesiones de ffmpeg y suma en `watch_log` (persona, día, título) una vez por minuto |
| `observability`, `sysmetrics`, `logging`, `runtimetune` | Métricas Prometheus, CPU/RAM del host, logger + buffer en memoria para el panel, ajuste del runtime a cgroups |
| `config`, `setup` | YAML + overrides `HUBPLAY_*`, preflight (ffmpeg, permisos), ajustes runtime en `app_settings`; asistente de primera ejecución |
| `domain`, `event`, `clock`, `procutil`, `testutil` | Errores, bus pub/sub, reloj inyectable, grupos de procesos, helpers de test |

### `addons`

- **Protocolo y catálogos.** Cliente genérico del protocolo Stremio, solo
  GET de JSON (`/manifest.json`, `/catalog`, `/meta`, `/stream`) por
  `imaging.SafeGet`; no ejecuta código de terceros. Add-ons del yaml
  (`addons.manifests`, por defecto solo Cinemeta) + los pegados en Admin →
  Fuentes (tabla `stream_addons`), manifests cacheados 6 h. `GET /home`
  (handler `online`) da las filas trending/new/top de los catálogos (1 h en
  caché) con `source` local/online por IMDb/TMDb, nunca por nombre; las
  imágenes pasan por `/addons/image/{key}` (solo URLs ya entregadas).
- **Películas y series de una cuenta Xtream** (paquete `xtreamvod`).
  Cada biblioteca `xtream` con `xtream_vod` (activado por defecto) es una
  fuente propia del servidor: cumple `addons.Backend` y entra por
  `Service.UseLocal`, así que listas, buscador, ficha y reproductor son los
  mismos. Ids `xt.<biblioteca>.<título>[:T:E]`, que no se preguntan a
  ningún add-on de fuera. Solo la ve quien tiene acceso a esa biblioteca
  (`online.LibraryAccess` lo pone en el contexto; sin él, nadie). Las
  listas se leen elemento a elemento y se guardan en memoria 6 h (la
  vieja se sirve mientras se renueva), fichas 10 min. Se quitan las
  categorías de adultos y las que dicen ser de un idioma no elegido
  (`iptv/vod_filter.go`); "ES - " delante de un título solo es etiqueta si
  se repite en la lista. No se descargan (solo torrents).
- **Reproducir.** `/addons/streams/{type}/{id}` da candidatos
  (claves opacas; la URL real, que puede llevar claves, nunca sale al
  cliente) y `/addons/play/{key}` decide directo (proxy con Range,
  `/addons/stream/{key}`) o HLS por `torrentstream.VODTransmux`
  (`/addons/hls/{key}/…`); si la fuente ya es una lista .m3u8,
  `/addons/m3u8/{key}/{ref}` la sirve reescribiendo cada URI a una
  referencia firmada (HMAC por proceso, atada a la clave: no es proxy
  abierto) para quedar en el mismo origen; las `proxyHeaders` del add-on van
  en cada petición al origen; el cliente del stream bloquea IPs privadas en
  el dial. El reproductor web (`OnlinePlayer`, con los controles del local)
  pasa a la siguiente fuente si una falla.
- **Quién la está viendo** (`online/viewers.go`). Una conversión o un
  torrent se suelta cuando lo deja el último aparato (por sesión de login),
  no el primero que cierra; el idioma va en la clave, así que dos aparatos
  en idiomas distintos no comparten conversión.
- **Seguir viendo.** Tabla `online_progress` (una
  fila por usuario y título; en series, el episodio), `PUT
  /me/online/progress` cada 15 s, en pausa y al cerrar; una película al 92 %
  se borra y al acabar un episodio se guarda el siguiente en 0, que se abre
  probando antes las fuentes con el mismo `bingeGroup` (`binge_group` en los
  candidatos). `/me/online/continue` lo junta la web con la fila local por
  fecha; la tarjeta abre la ficha con `?play=1`.
- **Audio y saltos.** `/addons/play/{key}?lang=` elige la pista del
  idioma de la app, si no inglés, si no la predeterminada
  (`torrentstream.AudioChooser`, `-map 0:a:N`); `?audio=N` pide otra con su
  propia sesión de remux. `?start=T` (saltar a lo no convertido) abre otra
  sesión desde el keyframe anterior a T (`torrentstream.Starter`, ffprobe
  `-read_intervals`; `-ss K -noaccurate_seek` antes de `-i`: con el corte
  preciso el primer segmento salía sin audio y hls.js rompía); la respuesta
  da `duration` y `start` para que la barra vaya en tiempo de la película.
- **Qué aguanta el aparato.** Un aparato que manda
  `X-Hubplay-Client-Capabilities` con `matroska` (la app de TV) va con las
  reglas de la biblioteca (`stream.Decide` vía `torrentstream.Planner`):
  HEVC, HDR y Dolby tal cual si los declara, y si hay que convertir solo el
  audio, AC3 5.1; en directo elige él la pista (`audio_index`) y sus
  conversiones no se comparten con la web. Un navegador sigue con
  `DecidePlayMode`.
- **Inicio.** Ocho filas fijas (`components/home/homeRows.ts`): seguir
  viendo, en directo, recién añadido, recomendados, tendencias, cine,
  plataformas y amigos; más las listas de los add-ons, apagadas de entrada.
  Cada persona las ordena o apaga en "Personalizar inicio" y se guarda en la
  preferencia `home.rows`. "Seguir viendo" junta por fecha lo de la
  biblioteca, lo online, lo empezado en servidores amigos y el siguiente
  episodio (`continueEntries.ts`). "Cine" y "Plataformas" son una fila con
  botones y solo piden la lista elegida, al acercarse a la pantalla.
  `/me/home/layout` es la lista larga de antes: la sigue usando la app de la
  tele, y la web la lee una vez para respetar lo que estaba apagado.
- **Listas de TMDb y de los add-ons.** Antes van las filas de TMDb
  (`online/tmdb_lists.go`, add-on "tmdb", tipo `all` si mezclan películas y
  series): tendencias de la semana, en cines, próximamente y "Popular en
  <plataforma>" para las plataformas de suscripción del país de la
  instalación (región sacada del idioma de TMDb: es-ES → ES;
  `/watch/providers`, `/discover?with_watch_providers`), con caché de 3 h;
  son ideas de qué ver: no se quita lo que no tiene fuente, y cada título
  abre su ficha como `tmdb:N`. Los demás catálogos de los add-ons (película
  o serie, sin extra obligatorio; los que ya llenan trending/new/top no se
  repiten) van en `/home` como `lists`, sin títulos: cada fila se pide con
  `/addons/list` al acercarse a la pantalla, y `/online/list/…` es su "ver
  todo" con `skip` (si el catálogo lo admite) y filtro por género. El add-on
  se identifica por un hash de su URL. Si un título trae `imdb_id` y su id
  no es de IMDb (`tmdb:…`), manda el de IMDb: ficha, fuentes y "lo tengo"
  van como con Cinemeta.
- **Descubrir.** Descubrir (`/archive`, con su propio buscador: el de la
  barra se oculta ahí; sin texto enseña las tendencias) usa
  `/addons/search`: los catálogos con extra `search` (como Stremio: buscar
  es saber qué existe; si se puede ver se sabe al abrir la ficha, que pide
  `/stream` una vez y el reproductor reutiliza).
- **Qué tiene fuente.** Inicio y Descubrir solo quitan lo que se sabe que no
  tiene fuente en ningún idioma; lo que solo la tiene en otro que los
  elegidos sale con `other_lang` (tarjeta "Otro idioma"; también lo apunta
  abrir la ficha, y una de TMDb lo sabe por el IMDb que se apuntó al
  abrirla) (`addons.Service.Availability`: comprobación en segundo plano y
  con cupo, recordada 6 h el sí y 1 h el no, que exige dos seguidos; lo
  mismo para varios títulos es relleno y no cuenta); lo que no se sabe sale.
  Cada fuente lleva `langs`, los idiomas que cita su texto, y la web prueba
  antes las del idioma elegido en la ficha.
- **Portada de Inicio.** `/me/home/hero` elige en el servidor hasta cinco
  títulos que la persona no ha empezado (una serie cuenta por sus episodios):
  turnos entre recién añadido, afín a lo que ve y lo que ven los demás, y se
  completa con lo mejor valorado. El orden sale de persona + día. Solo
  títulos con póster y fondo; sin logo si el título está traducido.
- **Ficha online.** La ficha online usa la portada de la local
  (`DetailHero`, color de fondo sacado del fondo, `HeroTrailer`); su tráiler
  es el de TMDb en el idioma de la app (o inglés) y, sin TMDb, el de
  Cinemeta. TMDb da también el reparto con foto y las relacionadas
  (`people`, `related`, en la misma petición
  `/movie/{id}?append_to_response=videos,credits,recommendations`); una
  relacionada se abre como `/online/movie/tmdb:N` y `/addons/meta` la
  traduce a IMDb (`/external_ids`), que es lo que entienden Cinemeta y las
  fuentes.
- **Textos traducidos.** Con `?lang=` (no inglés), `/home`, `/addons/search`
  y `/addons/meta` traducen título, sinopsis, póster y géneros con TMDb
  (`provider.IMDbFinder`, `/find` por IMDb; su caché HTTP de 7 días), con 4
  s como mucho: lo que no llegue sale como lo da el add-on.
- **Add-ons que fallan.** Un add-on que falla (`addons/health.go`) se vuelve
  a pedir a los 30 s, 1 min y cada 5 min, sirviendo su último manifest
  bueno; `/addons/streams` lo da en `failed` con su motivo (tls, timeout,
  rate_limited, server, network) y Admin → Fuentes enseña su último OK y
  último error; las comprobaciones de fondo no le preguntan mientras espera.
  Los errores citan solo el host: la ruta de un add-on configurable lleva su
  configuración.

### `torrentstream`

- **Encenderlo.** Motor BitTorrent (magnets, catálogo de Internet Archive,
  descarga a biblioteca, torrents de los add-ons), apagado por defecto. Para
  los add-ons lo enciende el admin en Admin → Fuentes
  (`torrentstream.Switch`, `/admin/system/addons/torrents`, al momento y
  recordado en `app_settings` como `addons.torrents`; con `torrent.enabled`
  en el yaml es ese motor, fijo).
- **Abrir una fuente.** Encendido, las fuentes `infoHash` de los add-ons
  (Torrentio sin debrid) son candidatos `torrent` (detrás de los enlaces,
  sin las de menos de 3 seeders; con 10 o más manda la calidad: 1080p, 4K,
  720p, y las grabadas en cine al final) y `/addons/play` las abre con
  `GetOrStartFile`: el fichero que dice el add-on (`behaviorHints.filename`,
  si no `fileIdx`; cada fichero de un pack es su sesión), magnet con los
  trackers del add-on (si tarda más de 5 s se va abriendo la siguiente,
  `play_spare.go`), y no empieza si lo que falta del fichero no cabe en
  el disco del scratch con 2 GB de margen. Las fuentes debrid (`[RD+]` sí,
  `[RD download]` no) van como enlaces; un enlace que acaba en un vídeo de
  aviso de Torrentio (`/videos/…_vN.mp4`) falla.
- **Límites de los add-ons**
  (`addons/ratelimit.go`): `/stream` de cada add-on y título recordado 10
  min; las comprobaciones de fondo van de una en una por add-on con 1 s de
  pausa y como mucho 12 por ventana de 10 min (36 si es debrid; Torrentio da
  30 títulos sin fuente cada 10 min, 90 con clave), y lo que pide quien
  reproduce no espera ni cuenta; un 429 pausa el add-on su Retry-After (si
  no lo da, hasta la siguiente ventana de 10 min; 15 como mucho), no cuenta
  como "sin fuente" y `/addons/streams` lo devuelve en `limited`.
- **Qué responde `/addons/streams`.** `/addons/streams` dice también `found`
  (las que dieron los add-ons), `dropped` (las que no se ofrecen, por
  motivo: idioma, torrents apagados, pocos pares, sin disco, debrid sin
  descargar, pistas en otro idioma, no reproducible) y `failed` (add-ons que
  no respondieron), para que la web distinga "no lo tiene" de "lo quita un
  filtro"; con `?any_lang=1` (y lo mismo en `/addons/play`) no se aplica el
  filtro de idiomas.
- **Idiomas de las fuentes** (`addons/languages.go`,
  `/admin/system/addons/languages`, guardado en `app_settings` como
  `addons.languages`): con alguno elegido solo se ofrecen las fuentes cuyo
  texto lo confirma (una palabra o su bandera con como mucho otra: "multi" y
  las listas largas de banderas de Torrentio, casi siempre subtítulos, no
  cuentan; castellano `spa` y latino `lat` van aparte: "latino", "latam" y
  🇲🇽 son `lat`, y en las pistas lo es la etiqueta con región que no es
  España o el título "Latino"), y `/addons/play` comprueba las pistas reales
  del fichero: sin ninguno de esos idiomas responde 422 `WRONG_LANGUAGE` (la
  web pasa a la siguiente) y la fuente no vuelve a salir.
- **Sin pares.** Un torrent sin pares falla a los 15 s (`Session.Ready`,
  primer trozo del fichero), y si deja de llegar mientras se analiza, tras
  15 s sin datos; en los dos casos no se vuelve a ofrecer en 10 min
  (`dropped.dead`), y si no queda ninguna en los idiomas elegidos la web
  pasa sola a las de otros (`any_lang`). Admin → Fuentes dice de cada add-on
  si da debrid o solo torrents (mirado con una película al añadirlo, 6 h).
- **Descargar a la biblioteca** desde una fuente
  (`online/download.go`, `POST /addons/download`, admin):
  `Manager.StartFileDownload` baja solo el fichero de la fuente (`FileSpec`)
  y lo copia a `<biblioteca>/Título (Año) [tmdbid-N]/…` (series: `Season
  NN`, en la carpeta de la serie si ya está), vía `.part` y sin pisar uno
  que exista; al acabar se suelta el torrent, se borra el scratch y se
  escanea la biblioteca. El cliente sube como mucho 64 KiB/s
  (`Options.UploadLimit`, `UploadRateLimiter`) y no siembra (`Seed` false).
- **Dónde baja cada torrent** (`torrentstream/storage.go`,
  almacenamiento por torrent): en el scratch si cabe; si no, en
  `.hubplay-torrent` de la biblioteca con más sitio (`SpareDir`, solo si se
  puede escribir; restos de antes borrados al primer uso); una descarga, en
  la de su biblioteca, y al acabar se mueve (`os.Rename`) en vez de
  copiarse; vale el `.part` completo (anacrolix no siempre lo renombra), la
  carpeta final se crea ya con el fichero y, si falla, lo bajado se queda un
  día para `RetryDownload` (quitarla de la lista lo borra). Antes de bajar
  se mira que no exista ya y que quepa en ese disco junto a lo que les falta
  a las otras.
- **Cola y cupo.** La cola se guarda en `app_settings` (`addons.downloads`)
  y sigue al encender el motor (`download_queue.go`). Las sesiones se
  cierran al descartar la fuente o 20 s después de cerrar el reproductor, si
  nadie más usa el torrent (`Player.closeTorrent`, `CloseInfoHash`); con el
  cupo lleno se cierra la más vieja sin lecturas en 90 s, y si no hay,
  `/addons/play` responde 503 `TORRENTS_BUSY`. Las descargas van en cola
  (`MaxDownloads`, 2) y no cuentan para el cupo. La web enseña su progreso
  en la barra de arriba (`DownloadsIndicator`, admin) con los eventos
  `torrent.download` de `/events`. El escáner no entra en carpetas que
  empiezan por punto.
- **Conversión (`VODTransmux`).** Su `VODTransmux` (directo / remux /
  reencode a HLS) lo reutilizan los add-ons; un enlace que corta o se calla
  15 s se retoma donde iba (`rangeReader`, 3 reintentos; va directo a la
  dirección final de la redirección y solo vuelve al enlace del add-on si
  caduca) y, si se cae del todo, la sesión se da por rota y no se sirve
  (ffmpeg cierra la lista como si hubiera acabado); la conversión espera si
  va ~10 min por delante del reproductor o quedan menos de 2 GB libres
  (`vodpace.go`), y con el disco justo borra lo visto salvo ~2 min (un salto
  atrás ahí da 410 y la web abre otra conversión); al recodificar baja a
  1080p como máximo y, sin GPU, solo recodifica si se pide (`?reencode=1`,
  "Convertir igualmente").

### `hubtv`

- **Parrilla.** HubPlay TV: canales de TV hechos con la biblioteca. La
  parrilla de un día es una función pura (`Generate`: plantilla de franjas,
  catálogo, fecha y estado del día anterior; semilla por canal y fecha, así
  que cada día es distinto y el mismo día da lo mismo) y se genera la
  primera vez que se pide (guía o "ahora") y se guarda en `hubtv_days` con
  su estado (siguiente capítulo de cada serie, cuándo salió cada película);
  no hay proceso de fondo.
- **Plantillas y huecos.** Plantillas en `templates.go` (cine, series,
  generalista, temático, infantil); con `on_the_hour` las franjas marcadas
  empiezan a su hora y el hueco de antes es `filler` (continuidad en el
  cliente: `/now` manda en `promos` lo que viene y las películas de las 12 h
  siguientes con su tráiler, que la web pone hablando por mensajes con el
  reproductor de YouTube). Para que ese hueco sea corto, las películas de
  antes se eligen entre las que encajan hasta la hora en punto (`packing`).
  Con `trailers`, entre película y película va otro `filler`, que la guía
  cuenta dentro de la de antes (`WithoutBreaks`): 3 min (`breakLen`, el
  tráiler de la siguiente) o, con `long_break`, 8 min como en el cine
  (`longBreakLen`: dos o tres estrenos y al final el de la siguiente, con su
  rato guardado). El orden lo pone el cliente: `nextGapTurn` en la web y
  `HubTvGapPlan.next` en la app, iguales. Solo se enseña un tráiler si cabe
  entero: su duración la dice el reproductor de YouTube antes de verse.
  `/premieres` da los estrenos de TMDb con tráiler, en memoria 6 h; en los
  canales infantiles o con edad máxima, solo los familiares.
  `session` marca la película que abre una cita de la plantilla (15:00,
  22:00): se calcula al servir, no se guarda. Horas de reloj con `time.Date`
  (el día del cambio de hora, sumar a medianoche descuadraba).
- **Créditos.** Una película ocupa hasta 10 s después de empezar sus
  créditos (`airTime`) y el cliente corta con un fundido al llegar al final
  de la franja, por la posición del vídeo. Dónde empiezan lo averigua
  `library.CreditsDetector` tras cada escaneo, una vez por película
  (`movie_credits`): el capítulo de créditos o, si no hay, el tramo final
  de letras sobre negro (ffmpeg, solo fotogramas clave del último 15 %, sin
  prioridad de disco). Si no está claro no se corta nada. Al encontrar
  nuevos, se rehacen los días que no han empezado.
- **Catálogo.** El catálogo sale de la biblioteca (`LibraryCatalog`:
  bibliotecas, géneros, sagas, series o a mano; episodios en orden, sin
  especiales).
- **API.** `/hubtv/channels` (con ahora y siguiente),
  `/hubtv/channels/{id}/now` (con `offset_s` para arrancar a mitad) y
  `/guide`; admin: `/admin/hubtv/channels` y `/admin/hubtv/preview` (la
  semana sin guardar). Editar un canal rehace los días que no han empezado.
- **Qué se repone y qué se oculta.** Al servir, lo programado cuyo fichero
  ya no está se repone con otra cosa que quepa en su rato (`Repair`, se
  guarda; con el catálogo vacío no, puede ser un disco sin montar), y lo de
  bibliotecas a las que quien mira no tiene acceso le sale como hueco
  (`Hide`; sin nada que pueda ver, el canal no aparece). Los clientes se
  reconectan solos y, si un programa falla 3 veces seguidas, ponen
  continuidad y lo reintentan a los 5 min.

## Base de datos

- SQLite por defecto (`modernc.org/sqlite`, sin CGO; WAL, `_txlock=immediate`).
  Postgres opcional (guía: `docs/operations/postgres.md`).
- Migraciones solo-subida en `migrations/sqlite` y `migrations/postgres`
  (goose); un test verifica que ambas existen a la par.
- Queries en `internal/db/queries/*.sql` y `queries-postgres/*.sql` →
  `make sqlc` → `internal/db/sqlc` y `sqlc_pg` (commiteados; test de
  drift en CI). Los repos de `internal/db` eligen dialecto en cada método.
- Acceso a contenido: predicado `library_access` + perfil → titular
  (ver `docs/CONVENTIONS.md`).

## Frontend (`web/`)

React 19 + Vite + TS estricto, Tailwind v4, Zustand, TanStack Query,
react-router v8 (rutas lazy), hls.js, i18next (`es`/`en`). Se compila a
`web/dist` y se embebe en el binario. `web/src/api/client.ts` es el único
cliente HTTP (núcleo en `api/http.ts`, un fichero por área en
`api/endpoints/`); `pages/admin/adminNav.ts` define el menú del admin. Tests
con Vitest; `knip` bloquea código muerto; smokes Playwright en `web/e2e`
(necesitan Chrome real por H.264).

### Cristal líquido (estilo iOS)

- Librería Liquid Glass (MIT, WebGL2) copiada tal cual en
  `web/src/components/liquid-glass/`, sin `@ui-sdk` (su contrato de popup
  se cumple a mano en `GlassMenu`). El motor de controles (`controls/glass/`)
  comparte un contexto WebGL2 y no pinta lo que está fuera de pantalla.
- Piezas propias en `components/common/`:
  - `GlassMenu`: todos los menús (avatar, "más opciones", `KebabMenu`,
    audio/subtítulos). En PC brota como una gota; es
    `fixed` y se cierra al desplazar. Su lienzo se monta al acercarse
    (ratón, foco o dedo): uno por botón pesaba en tablas.
  - `GlassSelect`: todos los desplegables. `GlassMenu` con la opción
    marcada; `<select>` nativo en táctil, si es `required` o con más de
    12 opciones.
  - `GlassPanel`: cajas (admin, desplegable de servidores, Ajustes).
    `flat` = mismo tono sin desenfoque, para cajas altas sobre fondo liso.
  - `GlassCheckbox` / `GlassSwitch`: casillas e interruptores; pintan al
    montar y al cambiar, nada en reposo.
  - `Modal` es `GlassCard`; `Sheet` (admin) es cristal CSS, flotante en PC; `Button` principal y "Reproducir" son cristal
    teñido del acento; `SeekGlass` es la barra de progreso del reproductor
    (el `<input type=range>` sigue debajo para arrastre y teclado).
  - `HubGlass` (barra de arriba, pestañas del móvil) repinta con un
    `scroll` sintético al cargar imágenes o acabar transiciones.
- Reproductor (`components/player/playerGlass.ts`): todo cristal CSS,
  porque el WebGL copia el DOM y no ve los fotogramas del vídeo. Play y
  ±10 s en círculos en el centro; el resto en una cápsula abajo a la
  derecha; menús, hojas, "siguiente episodio" y ayuda de teclado con la
  misma superficie. Con los controles ocultos `SeekBar` no se repinta.
- En pantalla táctil (`useCoarsePointer`) `GlassMenu` y `GlassPanel` usan
  cristal CSS (`backdrop-blur`): el WebGL iba a tirones en iPhone y bajaba
  el scroll de ~10 a ~4 fps con GPU emulada.
- Buscador (`SearchBar`, en la barra de arriba): en Películas, Series, TV
  en vivo y `/search` filtra la propia página (`?q=`); en el resto abre
  resultados. En el móvil ocupa la barra con "Cancelar". Antes de escribir:
  búsquedas recientes (`recentSearches.ts`, localStorage) y lo más visto.
- Navegación: la barra solo tiene enlaces (`navConfig.ts`). Películas y
  Series (`MediaBrowse`) llevan título y, en
  Películas, el selector de cristal Películas | Colecciones
  (`BrowseViewSwitch`, con `GlassLens`; `?view=collections`, y
  `/collections` lleva ahí). Sin género, orden ni filtros: rejilla por
  título. En móvil, `MobileTabBar` abajo y
  `/admin` es una lista estilo Ajustes del iPhone.

### Parrilla de TV (`components/livetv/`)

- Inicio de TV en vivo = `GuidePreview` (solo PC, ≥ 1024 px: programa
  señalado, vídeo del canal fijado a los 800 ms) + `EPGGrid`. En el
  móvil tocar una celda abre `ProgramDetailModal`; en PC la fija y un
  segundo toque al programa en directo lo reproduce. Por debajo de
  1024 px, selector Canales | Guía (`localStorage`): `NowList` (tarjeta por
  canal, tocar = ver; la "i" abre la ficha; los `health_status: dead`
  plegados al final) o la parrilla, que en el móvil
  acaba sobre la barra de pestañas y lleva "Ahora" flotante.
- La guía va por partes (`useGuide`): cada vista pide la de los canales que
  enseña, en tramos fijos de 4 h que valen media hora, y los de un mismo
  repintado van en una sola petición. La parrilla, las filas y horas a la
  vista (`useVisibleGuide`); `NowList`, de 60 en 60. Con un canal a pantalla
  completa solo se pide la suya. El contador "en vivo" y los destacados
  salen de `GET /me/iptv/channels/on-air` (cuántos emiten y seis de ellos).
- Tamaños en `epgLayout.ts` (PC y compacto < 640 px). Eventos delegados en
  el contenedor (`data-row`/`data-cell`/`data-s`/`data-e`): pasar el ratón
  solo escribe en el store `guideFocus` y repinta la vista previa, no las
  filas. Flechas por celdas según la hora; más de 50 canales, filas
  virtualizadas.
- El título de la celda que cruza el borde izquierdo se pega a él:
  `EPGGrid` le pone `data-stick` al hacer scroll y solo esa lleva
  `sticky` (ver `CONVENTIONS.md`).

## Despliegue

Dockerfile multi-stage (target `hwaccel` para VAAPI/NVENC, amd64),
`docker-compose.yml`, `deploy/` (compose de prod, nginx, TLS,
observabilidad). Releases con binarios + instalador Windows
(`docs/reference/windows-installer-signing.md`). CI en
`.github/workflows/` (tests Go con SQLite y Postgres, lint, web, E2E,
govulncheck, Docker, Release).
