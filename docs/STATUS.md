# Estado del proyecto

> Leer al empezar; actualizar al cerrar. Solo lo vivo (lo hecho está en
> el git log). Una línea por punto, máximo ~150 líneas.

Última actualización: **2026-12-10**.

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

1. Fusionar en `main` la rama `claude/awesome-volta-6g6jws` de los DOS
   repos (revisión completa del 2026-12-10, todo verde): el servidor manda
   `year`/`series_year` en "Seguir viendo", `openapi.yaml` vuelve a ser
   válido para generadores (tenía 11 errores; un test lo vigila) y la app
   manda `item` al guardar el progreso de un amigo (sus episodios ya salen
   en "Seguir viendo de tus amigos" con serie y T·E). Fusionar el backend
   primero.
   Para trabajar en la app: pedir al empezar que añada ese repo (con
   permiso de escritura) y leer su `docs/memory/project-status.md`. En la
   nube hay que instalar SDK y Gradle (su §2; probado el 2026-12-10).
2. Elegir de "Pendientes abiertos" (los marcados "Decidir" primero).
   Cristal líquido estilo iOS: en `main` desde 2026-12-10 para probarlo
   desde la imagen Docker; decidir si se queda tras verlo. Librería Liquid Glass
   (MIT, WebGL2) copiada tal cual en `web/src/components/liquid-glass/`,
   sin `@ui-sdk`. Puesto en: menú y buscador de arriba, botones redondos
   de la ficha, barra de pestañas abajo en móvil (`MobileTabBar`, sustituye
   al drawer; "Servidores conectados" pasa al menú del avatar), tarjeta
   del login, etiqueta del hero (cristal teñido), chips de categorías de
   TV en directo con lente, botón de volver de cristal en móvil fuera de
   las pestañas, y "Reproducir" de la ficha como cristal teñido (la
   barra flotante con Reproducir se quitó: no gustó), menú "más opciones" de
   la ficha y todos los menús (`GlassMenu` común: el menú brota del botón
   como una gota, `GlassPopup` "stretch" a ritmo "quick", con el contrato
   de @ui-sdk cumplido a mano; es `fixed` y se cierra al desplazar de
   verdad, porque su lienzo sobresale y ensanchaba la página). Lo usan el
   "más opciones" de la ficha, los `KebabMenu` de admin, el avatar (igual
   en PC y móvil; el cajón lateral se quitó) y los selectores de audio y
   subtítulos. En pantallas táctiles el menú es cristal esmerilado de CSS
   con fundido (la gota de WebGL iba a tirones en iPhone); en PC, la gota. `Button` es píldora y el principal cristal teñido del
   acento, como "Reproducir". `Modal` es cristal oscuro (`GlassCard`); `Sheet` (solo
   admin) sigue sólido. En móvil `/admin` es una lista de secciones estilo
   Ajustes del iPhone (tarjetas de cristal por grupo) y cada sección enlaza
   de vuelta; en PC sigue la barra lateral y `/admin` va al panel. Las
   cajas de admin (`AdminCard`, panel, bibliotecas, sistema, etc.) son
   `GlassPanel`: cristal WebGL con ratón y CSS esmerilado en táctil (el
   WebGL bajaba el scroll en móvil de ~10 a ~4 fps con GPU emulada).
   Casillas e interruptores con el dibujo de la librería (`GlassCheckbox`,
   `GlassSwitch`: pintan una vez al montar y al cambiar, 0 en reposo). El
   login ya no hace scroll en iPhone (`min-h-viewport` = `100dvh`; un test
   prohíbe `min-h-screen`). `/pair` vuelve a mostrar código y QR (los
   callbacks de `mutate` se perdían dentro de lazy/Suspense; ahora
   `mutateAsync`). En táctil el login no enlaza a "Vincula este
   dispositivo" (es para la TV); "Vincular una TV" está en el avatar. La
   barra de arriba solo tiene enlaces (sin desplegables, como Netflix):
   en Películas/Series hay un botón "Género ▾" (y "Biblioteca ▾" si hay
   varias) junto al título, con los géneros reales del catálogo (la lista
   fija en inglés de antes no filtraba con metadatos en español), y en
   Películas el carril de colecciones sobre la rejilla. Al usuario no le
   gustaron ni el megamenú ni una fila de etiquetas. Barra de progreso del reproductor con el dibujo
   del `RangeSlider` de la librería (`SeekGlass`, motor en
   `controls/glass/` copiado tal cual): píldora blanca en reposo, lente al
   arrastrar; el `<input type=range>` sigue debajo para arrastre y teclado. Tráiler del hero: "Saltar avance" arriba en móvil
   y el vídeo recortado por abajo para que sus subtítulos no tapen el título. Portada de las fichas
   rehecha sobre `DetailHero` (pelis y series iguales): en móvil franja
   de fondo arriba y todo el texto debajo, centrado; en PC póster al lado
   de la info. La info del medio (resolución, códecs, audio, subtítulos)
   va en la portada, no al final. Como en Jellyfin, la portada deja
   elegir audio y subtítulos antes de reproducir (`useTrackChoice`; el
   subtítulo de texto preferido sale marcado, los de imagen solo a mano
   porque obligan a transcodificar) y dice a qué hora termina. Reparto y relacionadas con scroll
   lateral. En la ficha móvil la barra lleva solo volver, y el
   título de la peli aparece en ella al pasar el del hero
   (`useTitleInBar`). No hay toasts en la app y el usuario prefiere no
   añadirlos. Pendiente: probar en móvil/tele reales (el perfil sin GPU
   apunta a `drawImage`, no a la librería), cargar el motor en diferido,
   ver si la barra de progreso de cristal pesa en la tele (pinta en cada
   `timeupdate` aunque los controles estén ocultos), y ajustes/admin de
   cristal (quedan los `<select>` nativos, ~22). Al marcar un permiso en
   admin se repintan ~3 s los botones de cristal de la página (venía de
   antes; mirar). No usar `live`: hilo principal al 100 %.
3. Cuando se pruebe la imagen nueva en un servidor real: orden de canales
   tras "Actualizar canales", admin en el móvil, invitar a un amigo, QR
   de emparejado, saltos y pausas largas, series de amigos, y
   transcode/IPTV con ffmpeg 8.1 (Alpine 3.24, sin probar con vídeo real),
   películas sin match en TMDb (ahora se ven con nombre limpio, p. ej.
   "Dune Part Two", y no el del fichero; las ya escaneadas se limpian en
   el siguiente escaneo), carpetas con `[tmdbid-N]`, series que TMDb
   renombra al idioma (ya no se duplican al llegar un episodio nuevo; las
   duplicadas de antes hay que borrarlas a mano), y cuánto tarda la indexación de keyframes tras escanear una biblioteca
   grande (lee cada fichero entero, de uno en uno).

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
- Con la ayuda de atajos abierta, espacio/flechas siguen mandando.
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
