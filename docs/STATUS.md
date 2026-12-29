# Estado del proyecto

> Leer al empezar; actualizar al cerrar. Solo lo vivo (lo hecho está en
> el git log). Una línea por punto, máximo ~150 líneas.

Última actualización: **2026-12-29**.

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

La auditoría por bloques está terminada en los dos repos (el detalle, en el
git log).

**Ahora: instalar y probar**, con Claude Code en el PC del usuario,
actualizando servidor y app a la vez. Los pasos (servidor, app por adb,
lista de pruebas y qué guardar si falla) están en el §0 de
`docs/memory/project-status.md` del repo de la app.

**Optimizar antes de la 1.0: terminado** (nueve bloques, #610 a #618, con
`/revisar <función>`; para 2-4 núcleos sin gráfica y 20.000 canales). Hecho:
canales, "En directo ahora" (98 → 43 ms), nombres de canal, saltos al
convertir en Windows (2,5 → 0,3 s), código que solo usaban los tests,
reescaneo sin abrir lo que no ha cambiado (3.000 ficheros: 1,4 → 0,1 s) y web
sin hls.js al arrancar (542 → 366 KB), guía de 800 canales (124 → 68 ms).
HDR a SDR en lo online, carpeta propia por torrent, HubPlay TV (montar el día:
290 → 51 ms por canal con 5.000 películas), una conexión de avisos por pestaña en vez de
dos. Servidores amigos: los carteles ya no gastan el límite general (salían 20
de 50 en blanco y luego no dejaba reproducir) y los subtítulos usan la caché
local. Mirado y no compensa: raíles personales (7 ms con 18.000 episodios),
`visibleTo` (1,4 ms con 5.000 títulos), filtrar fuentes (300 en 11 ms), la
lista de 20.000 canales (11 MB, pero viaja en 0,9 MB y 160 ms con dos hilos),
cargar un solo idioma (30 KB menos a cambio de otra petición). Administración:
el estado del servidor ya no recorre las carátulas (24 → 5 ms), y restaurar una
copia o migrar a Postgres ya no se cortan por tiempo.
Estudios y personas mandan ya fondo, sinopsis, nota y progreso, como las sagas
(`titleCard`): la app de la tele los enseña a pantalla completa.
Papelera: `DELETE /items/{id}` (administradores, solo películas) mueve el fichero
a `.hubplay-papelera` en su carpeta y a los 30 días se borra; se recupera en
Administración → Bibliotecas. Con Docker hace falta quitar el `:ro` de las
carpetas: si no, contesta `LIBRARY_NOT_WRITABLE`.
Falta probarlo en el servidor del usuario: pares de torrent, HDR con gráfica,
proveedor de canales, la tele y dos servidores amigos de verdad.

**Después**, por orden: lo que falle al probar; "Escala: 50 a 1.000
espectadores", fase 0 (abajo); "Revisión del proyecto" (abajo).

**Sin probar en casa** (con sus tests; lo que pide tele o internet no se ve aquí):
- Canales de HubPlay TV, falta la tele, YouTube y TMDb: "A continuación" la
  última media hora; ningún tráiler cortado ni pantalla gris (uno colgado se
  quita a los 6 s); pausa de cine de 8 min en HubPlay Cine (se elige en
  Ajustes del canal; se nota desde el día siguiente).
- Corte 10 s después de empezar los créditos. Se buscan en segundo plano
  tras el primer escaneo (horas con una biblioteca grande; log "credits
  detection done"). Si alguna corta antes del final, apuntar el título.
  Sobre imagen o de colores no se detectan. Decidir si también se cortan
  los episodios (`episode_segments`).
- Una sola conversión para quienes ven el mismo canal, en tele y móvil, y
  con conversión por gráfica.
- Menú de calidad (web y tele): elegir 720p convierte y sigue en el mismo
  punto; "Automática" vuelve al original.
- Web: al acabar una temporada sigue la siguiente. Al apagar o actualizar
  el servidor tarda 3 s, no 30.
- Reproducir: HEVC y 5.1 sin convertir donde se pueda; anime en 10 bits;
  cine a 24 fps sin tirones; Opus con sonido; elegir idioma en un MP4.
- MKV sin índice (Batman Begins, 15 GB): reanudar ya va en la tele (~10 s →
  ~2 s, 2026-12-26); falta probar a saltar. Al convertir
  (elegir calidad, subtítulos quemados) sigue lento; se quita del todo
  rehaciendo el fichero con `mkvmerge`.
- "Seguir viendo": se guarda al cerrar; salir en los créditos (90 %, igual
  en la tele) marca visto y ofrece el siguiente.
- Administración: Inicio con barras de carátulas (señalar un día cambia los
  dos paneles) y Estado con anillos. "Reproduciendo ahora" enseña a todos
  (original, canales, amigos, add-ons): probar con la tele y el móvil a la vez.
- Lo que ve cada uno se guarda en `watch_log` (tiempo real, TV incluida, sin
  contar pausas; 1 año). "Más visto" enseña quién si ven cosas varios. Ver
  que el tiempo de un canal y de una película cuadra. Ideas, si el usuario
  las pide: página de historial y guardar el CPU/RAM.
- Portada de Inicio: cinco títulos por persona que no ha empezado, distintos
  cada día, con el motivo en una línea; en el móvil, el póster a todo lo ancho, que se desliza.
  Ver con cuentas distintas que lo que sale tiene sentido, y si los títulos
  en texto (cuando el logo está en otro idioma) gustan.
- Inicio con ocho filas (cómo: `ARCHITECTURE.md`): ver que "Seguir viendo"
  trae el siguiente episodio y lo de amigos, que Cine y Plataformas cambian
  al pulsar y que lo que estaba apagado sigue apagado.
- "En directo ahora" de Inicio: logo entero sobre un
  fondo de su color o, si la guía la trae, la foto de lo que se emite; sin
  "ES:" ni "ᴴᴰ" en el nombre; tras los favoritos, los que más ve cada uno
  (30 días). Ver con la lista real qué logos vienen mal de origen (se
  cambian en el editor del canal). No se capturan los canales: cada captura
  gastaría una conexión de la lista.
- Permisos: el segundo admin no toca al propietario ni ve Ajustes del
  sistema, fuentes ni canales de HubPlay TV; límite de edad de un perfil (el
  primer escaneo pide la clasificación a TMDb y tarda más).
- Biblioteca: lo borrado del disco deja de salir y vuelve con el fichero;
  renombrar conserva el progreso; subir archivos (permiso y espacio en
  Admin → Usuarios → menú → "Subidas").
- Listas IPTV: los canales `rtmp`/`rtsp`/`udp` se saltan y se dice cuántos.
- Ordenar canales en el móvil: "Guardar" queda por encima de la barra de
  pestañas; guardar una lista ya no borra el orden de las otras (sí lo hace
  "Restaurar", que las devuelve todas a la vez).
- Desactivar y activar listas de TV (Bibliotecas → ⋯): que desaparezca y
  vuelva también en la tele.
- "Todas las listas" al ordenar canales (admin y personal): mezclar canales
  de varias listas y verlo igual en la web y en la tele. **La app nueva
  necesita este servidor: actualizar primero el servidor.**
- TV en vivo en Safari del iPhone con la lista de 4.216 canales: que ya no
  se quede parado (la guía va por partes y las respuestas con gzip; en un
  móvil emulado, de 17 MB al entrar a 0,2 MB).
- Tráiler en la web (ficha y HubPlay TV): sin título ni controles de
  YouTube y centrado, en PC y móvil. Aparece a los ~3 s, cuando YouTube ya
  ha quitado los suyos. Probado con un reproductor simulado.
- Carátulas de Inicio: un solo tamaño (220 px en PC, 140 en móvil; se
  cambia en `railSizes.ts`) y al pasar el ratón crece la tarjeta entera
  sin recortar la imagen, ni borde de color. Ver si en el móvil gustan así de pequeñas.
- Películas y series de una cuenta Xtream real: filas en Inicio, Descubrir,
  ficha, reproducir y saltar; que no salga nada de adultos ni de otro
  idioma (si pasa, apuntar el nombre de la categoría). Log "lista de la
  cuenta Xtream": títulos y ms. Con una cuenta de 1 conexión, ver canal y
  película a la vez no se puede. Un panel en la red local no reproduce (se
  bloquean las IP privadas).
- Servidores amigos (los dos al día; el límite de carteles lo quita el que
  comparte): se conectan solo por enlace y la
  campana avisa a quien invitó; biblioteca entera, saltos en el vídeo, y
  volver tras desconectarse (en los dos lados, y compartir de nuevo).

Camino a 1.0: `docs/ROADMAP.md` → "Versión 1.0".

1. **Probar en el servidor real.** La imagen de `main` ya lo trae todo;
   desde la nube no se puede comprobar:
   - Fichas: tráiler solo en el idioma de la app (los guardados en inglés
     siguen hasta actualizar metadatos); portada 16:9 en el móvil; textos
     secundarios en blanco translúcido; saga con "Continuar/Siguiente".
   - Títulos: el siguiente escaneo pone el de TMDb a las 184 películas que
     tenían el nombre del fichero (log: "item title changed" / "failed to
     complete item").
   - Identificación: ahora mira el número de la entrega, el año de la
     carpeta, `{imdb-tt…}` y la duración si hay varias con el mismo título; y
     elige carteles por idioma y votos. Las ya mal emparejadas se corrigen
     con "Actualizar metadatos" de la biblioteca (busca por el fichero), y
     las que queden, con "Identificar", que enseña carpeta, duración,
     idiomas y el título grabado en el vídeo. También busca por los títulos de
     otros países ("Duro de matar") y sin el orden de la saga ("01. Star
     Wars…"), con el número en cifras o en romanos. TMDb en español (Admin → Proveedores)
     para que los textos salgan en castellano.
   - Series: se entienden "Cap.105", "T1E05" y "Capítulo 5"; una carpeta por
     temporada es una sola serie. Los episodios que quedaron sueltos se
     colocan en el siguiente escaneo, y las series que ya salían repetidas se
     unen (mismo nombre y mismo id de TMDb).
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
     otros idiomas, saltos de un torrent; con torrents de verdad: que elija
     bien la primera (1080p, sin contar subtítulos como audio), que abra la
     segunda si tarda y el aviso de descarga parada. En el servidor falta
     publicar `42069` TCP/UDP en su compose y abrirlo en el router.
   - **Pendiente**: subtítulos (add-on OpenSubtitles); descargar temporada
     entera y enlaces debrid; búfer limitado al ver un torrent (hoy baja el
     fichero entero, llena el disco); recordar la fuente que funcionó;
     ocultar/ordenar listas en Admin → Fuentes; fuentes sin rangos con el
     moov al final fallan; las conversiones online no cuentan al repartir la
     CPU entre las de la biblioteca (`AutoHeight`).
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
4. **App de TV** (`Hubplay_Demo_Android`): añadir ese repo con escritura y
   leer su `docs/memory/project-status.md` (en la nube hay que instalar SDK y
   Gradle, su §2). La guía también va ya por partes (sin probar en la tele).
   **Pendiente: las ocho filas de Inicio en la tele.** Sigue con la lista
   larga (`/me/home/layout`), así que ordenar en la web no cambia la tele.
   Pasarla a la preferencia `home.rows` y entonces borrar del servidor
   `me_home_layout.go` y `because-you-watched`.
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
   distingue. EnerGeek Retro/Fan: no se sabe si el doblaje es latino.
   Pluto TV (152 canales) y Samsung TV Plus (149) se eligen al agregar
   España, cada una como biblioteca aparte, con guía en todos: **falta ver
   que el vídeo va** (pasan por `jmp2.uk`, ajeno). Un canal nuevo en otro idioma se cuela
   hasta apuntarlo en `public.go`. Con varias a la vez: TDT primero con los
   números de la tele, Pluto desde el 1000, Samsung desde el 4000 y cada
   canal una sola vez (por nombre: "La Promesa (RTVE)" y "RTVE La Promesa"
   siguen siendo dos). iptv-org no tiene tramo: sus números chocan.
   La lista de Plex no se ofrece (lleva el token de otra persona).
   Las listas y guías se actualizan solas por defecto (24 h y 6 h), también
   las que ya había: el programador activa lo que nadie configuró.

7. **Listas IPTV propias (2026-12-22):** M3U (por URL o subiendo el
   archivo), Xtream Codes y HDHomeRun en "Agregar biblioteca", en la lista
   personal de un usuario y al editar. User-Agent y Referer por canal si la
   lista los trae, o un User-Agent para toda la biblioteca.
   Probado con servidores simulados; **falta con una cuenta y un
   sintonizador reales**. Pendiente: que un título de TMDb o Cinemeta se
   pueda ver desde la cuenta Xtream (hoy solo desde sus propias filas y el
   buscador); al cambiar la clave de Xtream cambian las URLs y se pierden
   logos y guías puestos a mano por canal.

## Escala: 50 a 1.000 espectadores

Auditoría hecha el 2026-12-26 midiendo el binario real; **no se ha tocado
código**. Diagramas, cifras, Go contra Rust y gráficas: `docs/reference/streaming.md`
§10. Cómo repetir las pruebas: `docs/operations/perf-measurement.md` §6.

**Conclusión:** el servidor mueve 1.000 espectadores con menos de un núcleo.
Fallan antes el proveedor (una descarga por espectador en canales HLS), las
conversiones (no se comparten) y la red. Seguir en Go, sin reescribir.

**Encontrado, por lo que duele antes** (todo comprobado salvo donde se dice):
- Hecho en `optimizar-1.0`, sin probar en casa: una descarga por trozo y lista
  de canal HLS para todos (128 MB de tope), sesión antes que DNS, corte de un
  proveedor colgado a los 30 s, límite de escritura que se renueva, disyuntor
  que se vacía y 64 conexiones reutilizables por proveedor.
- **Tope de 10 canales MPEG-TS** (`config/defaults.go:64`): de 50, 40 no
  arrancan. Cada uno cuesta 0,3 % de un núcleo y 17 MB: calcularlo con la RAM.
- **La misma película se convierte una vez por persona**
  (`stream/manager.go:271`): 14 veces más ffmpeg con 12 personas.
- **Remux sin tope global** (`stream/manager_start.go:19`), y tres cupos que no
  se conocen: biblioteca, canales y online (los enlaces, sin tope).
- **Cuatro consultas a la base por segmento HLS**: el 28 % de la CPU.
- **Fichero original: nada suelta a un cliente que deja de leer** (2 gorutinas y
  2 ficheros cada uno; visto 85 s). Es lo que hace una tele en pausa: plazo largo.
- Leído, sin medir: arrancar un canal deja esperando a los demás (candado en
  `iptv/transmux.go:341`); al apagar, los canales se cierran de uno en uno; los
  trozos de canal van a disco (500 MB/s con 1.000 canales a 4 Mbit/s); avisos
  en vivo, 100 conexiones para todo el servidor (`handlers/sse_limiter.go:14`).

**Plan** (cada fase vale por sí sola y lleva su prueba):

| Fase | Qué | Impacto · coste · riesgo | Hecha si |
|---|---|---|---|
| 0 | Hecha salvo métricas del proveedor y banco de pruebas en `cmd/` | medio · bajo · bajo | — |
| 1 | Hecha; falta el ensayo con 1.000 en un canal y 1.000 canales | — | 5 conexiones o menos y 0 cortes; 1.000 canales sin pasar del tope |
| 2 | Compartir el remux entre personas; un solo presupuesto de conversiones; tope de canales según la RAM; límite de disco por sesión | alto · medio · medio | 12 personas con una película gastan como una; lleno, aviso claro |
| 3 | Permiso firmado por reproducción; control y vídeo separados dentro del binario | medio · medio · medio | 0 consultas por segmento; quitar un acceso se nota al caducar el permiso |
| 4 | VAAPI y QSV con todo en la gráfica y vuelta automática a lo de hoy | alto con gráfica · alto · alto | más sesiones con la misma imagen, medido en casa |
| 5 | Varios nodos: modo «solo vídeo», cada canal siempre al mismo, clave de firma común, Postgres | solo a gran escala · muy alto · alto | se cae un nodo y sus canales vuelven en otro |

Seguir por la fase 2; los ensayos largos (12 min, 8 h, 72 h) están sin hacer.
La 4 necesita la gráfica; la 5, solo si una máquina no
basta. Reescribir en Rust: descartado con medidas.

## Revisión del proyecto

Auditorías por áreas con `/auditar <área>`. Orden: actualizar el servidor,
`ffmpeg`, `errores`, `rendimiento`, `reproduccion`, `pesos`, `bd`, `logs`, y
luego el resto. Lo
que falta para una app completa: `ROADMAP.md` → "App completa".

Primera pasada de `ffmpeg` y `errores` (2026-12-26, leyendo el código; medido
donde se dice):
- **Canal caído, con su causa** (hecho, sin probar en casa): `UPSTREAM_REJECTED`
  (lista caducada o en uso), `UPSTREAM_NOT_FOUND` y `UPSTREAM_TIMEOUT`; la web
  y la app de TV tienen un texto para cada uno. Con el canal ya en pausa por
  fallos repetidos (`CIRCUIT_OPEN`) aún sale el aviso general.
- **Miniaturas y huellas de intros con prioridad baja** (hecho, sin probar en
  casa); con alguien viendo algo tardan más. Los subtítulos no: siempre hay
  alguien esperándolos.
- **Canales convertidos** (hecho, sin probar en casa): sin entrelazado y con
  segmentos de 2 s a cualquier velocidad, medido por CPU. Con NVENC y QSV
  depende de `-forced-idr`, sin probar. Lo mismo en lo online (segmentos de
  4 s) y, en la biblioteca, el entrelazado.
- **NVENC en la biblioteca** (hecho, medido con una RTX 4060): los trozos
  salían de 10,4 s en vez de 6; con `-forced-idr`, bien. QSV, igual pero sin
  probar.
- **HDR a SDR por CPU, a la mitad** (hecho, sin probar en casa): se reduce la
  imagen antes de pasar el tono. Medido con HDR real llevado a 4K, 3 s: a
  1080p, 26,9 → 13,9 s de CPU; a 720p, 27,5 → 9,5. La imagen es la misma a la
  vista (53 dB entre las dos; comprimir a 4 Mb/s la cambia más, 43-46).
- **Lo que aguanta el equipo, medido** (`stream/speed.go`; hecho, sin probar en
  casa): al minuto de arrancar y sin nadie viendo nada, convierte una muestra
  y lo guarda en `speed.json` de la caché. En automático no se ofrecen las
  calidades que no llegan a tiempo real; a mano, sí. Lo online usa el mismo
  límite y el mismo preset. Acierta con 1, 2 y 4 núcleos; con gráfica, los
  costes por tipo de vídeo son los de la CPU: mirar que no baje de más.
  Con otra conversión en marcha se reparte la velocidad y baja antes de
  calidad (hecho, sin probar en casa). El tope de sesiones sigue yendo por
  núcleos.
- **Medido a 2 hilos sin gráfica** (vídeo fabricado de una escena real): a 720p,
  H.264 y HEVC de 10 bits 1080p van a 3-3,7x, 1080i a 3,2x y 4K HEVC HDR a
  0,9x. Cambiar los filtros no ahorra nada: solo queda convertir menos.
- Sospechas, falta la gráfica: NVENC sin `-b:v` en canales y online se
  quedaría en 2 Mb/s; con GPU los fotogramas bajan a memoria para escalar, y
  hacerlo entero en la gráfica ahorraría CPU.

Claridad, lo siguiente si se sigue por ahí (funciona, sin prisa):
- Funciones largas: `run()` de `cmd/hubplay` (351 líneas),
  `BuildFFmpegArgs` (235), `ContinueWatching`,
  `runRefreshEPG`, `mkvCues`, `ItemRepository.List`.
- Web cerca de 600: `FolderBrowser` (subidas),
  `ItemDetail`. `liquid-glass` es copiado: no tocar.
- React Doctor: quedan 27 errores y 179 avisos en la web. Reproductor
  repasado: los de limpieza de efectos (`useHls`, `useLiveHls`,
  `useSourceAttach`) son falsas alarmas. Quedan ahí los diálogos sin foco
  atrapado.
  Los 7 de datos sin refrescar y los de administración, mirados: falsas
  alarmas el orden de canales y los dobles clics. Quedan los de tamaño y
  animaciones, etiquetas de formulario y `span` pulsables dentro de
  botones (`ChannelCard`, `NowNextRow`).
- Babel se queda en la 7 hasta que el compilador de React soporte la 8.
- 35 `time.Sleep` en tests (la convención pide no usarlos).
- `TestValidatePeerURL_AcceptsPublicHTTPS` necesita DNS: falla en la nube,
  pasa en CI.

## Dependencias

- TypeScript se queda en 6.0: typescript-eslint aún no admite TS 7.
- pnpm se queda en 11: con la 12, Dependabot no crea avisos de seguridad
  para proyectos que fijan versión (limitación anunciada por GitHub).
- Revisadas todas el 2026-12-24: al día y sin avisos de seguridad. Por
  decidir, de más a menos útil:
  - Imagen `hwaccel` a Ubuntu 26.04 (ffmpeg 6.1 → 8): mejor con gráficas
    nuevas, pero hay que probarla con la gráfica real y mirar antes lo de
    `-b:v` con QSV.
  - `grandcat/zeroconf` (anuncio en la red local) sin versión desde 2020:
    funciona; probar un cambio pide la tele en la misma red.
- Go 1.28 y sqlc 1.32 recién salidos o en pruebas: esperar a Dependabot.
- Release sin Windows ni Linux el 2026-12-24 (#599 y #600): FFmpeg-Builds se
  mudó de cuenta y perdió el tag `latest`; ahora se busca su última
  publicación con el fichero. Ver que la siguiente release sale entera.
- Release: los dos de macOS se compilan en Linux (los Macs de GitHub a
  menudo no se asignaban y cancelaban la release); el instalador de
  Windows descomprime con 7z.

## Pendientes abiertos

Los heredados de audits antiguos están sin verificar.

**Reproducción e IPTV**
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
- El reaper del torrent puede adelantarse al del VOD (T-6).
- `DownloadAll` baja también basura; una copia a medias deja ficheros.

**Subidas**
- Borrar una película subida a mano en el disco (no desde Subidas) no
  devuelve su espacio a quien la subió.

**Config y operación**
- `trusted_proxies` incluye la red de Docker: con userland-proxy se cree
  el XFF de cualquiera.
- Sin validar `bind`/`base_url`; sin alertas ni copia periódica.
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
