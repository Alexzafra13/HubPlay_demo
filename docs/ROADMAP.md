# Roadmap de producto — "mi Plex/Jellyfin"

**Visión:** un servidor de casa que lee tus carpetas y las rellena solo
con carátulas y fichas, reproduce **cualquier** fichero en la tele o el
navegador saltando adelante y atrás sin tirones, y te deja compartir tu
biblioteca con amigos que también tienen HubPlay, emparejando la tele con
un QR.

**Objetivo final:** terminar la app de TV en Kotlin
(`Alexzafra13/Hubplay_Demo_Android`) sobre un servidor en el que todo
funcione. Prioriza lo que desbloquea la app de TV.

Estado de cada pilar a 2026-11-30. Lo pendiente concreto y su orden está
en `docs/STATUS.md`.

## 1 · Biblioteca y metadatos

**Terminado =** apuntas a una carpeta y en minutos ves pelis y series con
póster, fondo, sinopsis, reparto y tráiler; lo nuevo aparece solo; si algo
sale mal se corrige con "Identificar".

Hecho: escaneo + watcher + scheduler, TMDb + Fanart (clave del admin o incluida en la build),
blurhash, trickplay, identificar/refrescar, saltar intro por capítulos,
colecciones, estudios (arreglados con la migración 059), personas.
**Falta:** logos de canal que dan 404; decidir si basta la detección de
intros por capítulos.

## 2 · Reproducción — adelante/atrás sin problemas

**Terminado =** cualquier fichero arranca en < 3 s y un salto a cualquier
punto reanuda en < 2 s **en el sitio exacto**, en web y TV. Criterio
automático: `scripts/seek-check.py` en verde (lo está desde 2026-11-26).

Hecho: transcode alineado; remux por segmentos sobre keyframes reales
(cada segmento es un ffmpeg corto e independiente; adelante y atrás son lo
mismo); DirectPlay por range requests.
**Falta:** probarlo en la tele real (ExoPlayer); revisar el desfase de
+1,4 s del transcode inicial; poda de la caché `keyframes/`. Hecho
2026-12-09: keyframes indexados tras cada escaneo. Hecho 2026-11-30: salto
lejano en transcode sin la espera fija de 2 s (0,5–1 s) y la sesión
sobrevive a pausas largas.

## 3 · Compartir con otros servidores (federación)

**Terminado =** emparejas con un amigo con un enlace, eliges qué
bibliotecas compartes, y su contenido sale en tu web **y en tu tele** como
una sección más, con progreso propio.

Hecho: emparejado por enlace con clave verificada, Ed25519, revocación,
compartir por biblioteca (browse/play/download), navegar, buscar, seguir
viendo, pósters en miniatura, streaming HLS (también de MP4 DirectPlay),
series (temporadas/episodios) en servidor y app de TV. Límite de
concurrencia por amigo.
Hecho 2026-12-09: series de amigos en la web (temporadas y episodios) y
episodios en "Seguir viendo de tus amigos" (el cliente manda con el
progreso los datos para pintarlo; la app de TV aún no).
**Falta:** que la app de TV mande esos datos; saltar más allá de lo ya codificado cuando el amigo
transcodifica; probar con dos servidores reales. Hecho 2026-11-30: sin
429 a mitad de película (F-5) y la reproducción sobrevive a pausas
largas.
Sin cuota de ancho de banda ni descarga a tu servidor (no implementado).
Uno de los dos servidores debe ser accesible desde Internet (o misma red /
Tailscale).

## 4 · Emparejar la tele con QR

**Terminado =** la tele muestra un QR; lo escaneas con el móvil, inicias
sesión si hace falta, confirmas, y la tele entra sola.

Hecho: flujo RFC 8628; el QR abre `/link?code=…` y el código sobrevive al
login y a "¿Quién está viendo?". El escáner dentro de la página solo va
con HTTPS (en HTTP sirve la cámara nativa del móvil).
**Falta:** probarlo en real contra el servidor desplegado.

## 5 · App de TV (Kotlin)

Funciona en la tele real: login/emparejado, Inicio con rails, catálogo,
fichas, reproductor con audio/subtítulos, TV en directo con guía, buscar,
colecciones, compartido por amigos. Su estado detallado está en su propio
repo (`docs/memory/project-status.md` de la app).
**Falta:** desplegar el servidor actual y probarlo todo en la tele; bugs
(logos de canal, ficha sin artwork, `CollectionDetailScreen`); release
(firma, Baseline Profile, Play Store).

## Versión 1.0 (servidor)

Hoy no hay ninguna etiqueta: solo `nightly`. Una etiqueta `v*` publica la
release estable (instaladores incluidos). Plan: `v0.9.0` como candidata
para probar en la tele; `v1.0.0` cuando esto esté hecho:

1. **Funcionalidad:** keyframes en segundo plano y series de amigos en
   la web (hechos); probado en un servidor real
   con la tele (pilares 2–4).
2. **Decisiones abiertas** (marcadas "Decidir" en `STATUS.md`): cierre de
   sesión si el refresco falla por red, `config.Save` que pisa `${VAR}`,
   SSE al apagar, descarga de imágenes y DNS rebinding, `trusted_proxies`
   con la red de Docker.
3. **Limpieza:** hecha (OpenSubtitles fuera, `hubplay.example.yaml`
   completo y con test, `SECURITY.md`).
4. **Código:** hecho (ningún fichero pasa de ~600 líneas; ESLint con
   reglas type-aware).
5. **Release:** `NSSM_EXPECTED_SHA256` fijado, instalador de Windows
   probado; firma SignPath opcional (sin ella avisa SmartScreen).

## App completa (después de la 1.0)

Lo que separa "funciona" de "da gusto usarla". Revisado contra el código el
2026-12-26: nada de esto existe aún, salvo donde se dice. Por orden sugerido.

**Que no te deje tirado**
- [ ] Copia de seguridad automática (cada noche, guardando las últimas 7).
      Hoy es a mano, o sola antes de migrar.
- [ ] Probar que una copia se restaura en un servidor vacío.
- [ ] Avisos al admin fuera de la web (Telegram, ntfy o webhook): poco disco,
      lista de TV caída, copia fallida. La base de datos ya trae tablas de
      webhooks sin usar.
- [ ] Panel Estado (ya existe, con consumo y discos): añadir cada pieza
      (ffmpeg, gráfica, TMDb, listas, add-ons) en verde o rojo, y qué hacer
      si está en rojo.

**Que se entienda**
- [ ] Registros en el idioma de la plataforma. Hay ~690 mensajes, casi todos
      en inglés y unos 40 en español. Propuesta: en `docker logs` quedan
      técnicos y en un solo idioma (para buscarlos y pedir ayuda); los que
      importan al admin llevan un código y el panel Registros los enseña
      traducidos (`es`/`en`) con qué hacer, y el original al desplegar.
      Empezar por errores y avisos de TV, escaneo y reproducción.
- [ ] Errores para quien mira: qué pasa y qué puede hacer, nunca un código.
- [ ] Botón "Copiar diagnóstico": versión, equipo y últimos registros, con
      las claves tapadas, para pegarlo en una conversación o en una issue.

**Que se vea bien**
- [ ] Retardo de subtítulos (web y tele).
- [ ] Volumen igualado entre títulos y canales, y modo noche.
- [ ] Varias versiones de una película (4K y 1080p) en una sola ficha.
- [ ] Fuera de casa, elegir solo la calidad según la conexión. Al convertir ya
      se ofrecen varias (HLS); falta decidirlo cuando iría en directo.

**Que sea tuya**
- [ ] "Mi lista", igual en la web y en la tele. El corazón de favorito ya se
      guarda por persona; falta un sitio donde verlos juntos.
- [ ] Traer lo visto desde Jellyfin o Plex, y sincronizar con Trakt.
- [ ] Verificación en dos pasos para el admin si se abre a internet.
- [ ] Aviso de "nuevo episodio" de lo que sigues.

## Ideas (no comprometidas)

"Ver juntos" (SyncPlay), control remoto desde el móvil, acceso desde fuera
sin abrir puertos, ver sin conexión en el móvil, Chromecast (descartado en
la app de TV).
