# Fuentes online: debrid y torrents

Las fuentes de streaming son add-ons de Stremio (Admin → Fuentes). Muchos,
como Torrentio, no dan enlaces sino **torrents**. HubPlay puede verlos de
dos maneras.

## 1. Con un debrid (recomendado)

Un servicio debrid (Real-Debrid, TorBox, AllDebrid, Premiumize…) baja el
torrent en sus servidores y da un enlace http. Va como cualquier enlace:
arranca en 1–2 s, los saltos son inmediatos y tu servidor no comparte
nada.

1. Entra en la página de configuración del add-on (Torrentio:
   `https://torrentio.strem.fun/configure`), elige el debrid y pega su
   clave.
2. Copia la URL del manifest que genera y pégala en Admin → Fuentes.
3. La fuente debe salir con el aviso **"Debrid"**. Si sale "Solo da
   torrents", la URL no lleva el debrid.

HubPlay solo ofrece lo que el debrid ya tiene (`[RD+]`, `[TB+]`…). Lo que
aún no tiene (`[RD download]`) y los vídeos de aviso de Torrentio
("descargando", "límite superado") se descartan y se pasa a la siguiente
fuente.

**La URL del manifest lleva tu clave del debrid: trátala como una
contraseña.** HubPlay no la enseña (solo el host) ni la escribe en los
logs.

## 2. Sin debrid: el motor torrent del servidor

Admin → Fuentes → **"Ver torrents en el servidor"**: al encenderlo el
servidor baja el torrent y lo emite mientras baja. Va al momento, sin
reiniciar, y se recuerda. (Con `torrent.enabled: true` en el yaml queda
encendido siempre y el interruptor no se puede apagar.)

Arranca en 10–60 s según los pares, y saltar lejos espera a que lleguen
esas piezas.

- Se ve el fichero que dice el add-on: en un pack de temporada, el
  episodio elegido.
- Usa los trackers que da el add-on y descarta los torrents con menos de
  3 seeders. Con 10 o más, primero los 1080p, luego 4K y 720p; las
  grabadas en el cine, las últimas. Si una tarda más de 5 s, va abriendo
  la siguiente.
- Una descarga que lleva 2 min sin recibir nada lo dice y deja elegir otra
  fuente; a los 30 min (`download_stall_timeout`) se da por fallida.
- Solo baja lo que se ve. Si el fichero no cabe en el disco del
  `data_dir` (con 2 GB de margen), no empieza: un remux 4K pesa 60–90 GB.
- Al cerrar, la sesión se suelta a los `idle_timeout` (5 min) y se borra
  lo bajado.
- Los enlaces van siempre antes que los torrents en la lista de fuentes.

**Tu IP queda a la vista de todos los pares del torrent**, y bajar
contenido con derechos puede ser ilegal donde vives. Si lo usas, pon
HubPlay detrás de una VPN. Con docker-compose y
[gluetun](https://github.com/qdm12/gluetun) queda así:

```yaml
services:
  gluetun:
    image: qmcgaw/gluetun
    cap_add: [NET_ADMIN]
    devices: [/dev/net/tun:/dev/net/tun]
    environment:
      - VPN_SERVICE_PROVIDER=...    # el tuyo, ver la wiki de gluetun
      - FIREWALL_OUTBOUND_SUBNETS=192.168.1.0/24   # tu red de casa
    ports:
      - "8096:8096"                 # los puertos de HubPlay pasan aquí
    restart: unless-stopped

  hubplay:
    # ... lo de siempre, sin "ports:"
    network_mode: "service:gluetun"
    depends_on: [gluetun]
```

Así todo el tráfico de HubPlay sale por la VPN; si la VPN cae, gluetun
corta la salida en vez de usar tu IP.

## 3. Descargar a la biblioteca

En la ficha online, un administrador tiene el botón de descarga (y uno
por episodio en las series). Lista todas las fuentes, también en otros
idiomas, con su peso, pares e idioma; por ahora solo se descargan los
torrents (con el interruptor "Ver torrents en el servidor" encendido).

- Se baja solo el fichero elegido: de un pack de temporada, el episodio.
- Queda en la carpeta de la biblioteca de películas o de series con el
  nombre que el escáner reconoce: `Título (Año) [tmdbid-N]/…`; un episodio
  va a `Season NN`, dentro de la carpeta de la serie si ya la tienes. Al
  acabar se escanea la biblioteca y la ficha pasa a "En tu biblioteca".
- Mientras baja se sube a otros como mucho 64 KB/s (sin subir nada muchos
  pares no envían); al acabar se quita el torrent y no se comparte nada.
  Tu IP la ve el resto del enjambre mientras baja: para eso, la VPN de
  arriba.
- Antes de bajar, se mira el fichero de verdad (hasta un minuto): si no es
  la resolución que dice su nombre o no trae audio en tu idioma, avisa y
  eliges descargarla igualmente u otra. De entrada, la lista solo enseña
  las fuentes que confirman audio en tu idioma.
- Si ya hay un fichero con ese nombre no se pisa: la descarga falla.
- Baja en una carpeta oculta de esa biblioteca (`.hubplay-torrent`) y al
  acabar se mueve a su sitio: no ocupa el disco del sistema ni el doble.
  Si la biblioteca es de solo lectura, baja en `/cache` y se copia.
- Dos descargas a la vez; las demás esperan "En cola".
- Al ver un torrent que no cabe en `/cache`, también baja en la carpeta
  oculta de la biblioteca con más sitio (y se borra al cerrarlo).

## 4. Si un add-on deja de responder (bloqueos de la operadora)

En España, en horario de fútbol, las operadoras cortan IPs de Cloudflare
(donde está Torrentio) y devuelven un certificado falso. HubPlay lo
rechaza, como debe, y lo dice: el reproductor pone "Torrentio no
responde: el certificado no es válido…" y Admin → Fuentes enseña desde
cuándo falla y cuándo respondió por última vez. Mientras, se le vuelve a
preguntar a los 30 s, al minuto y luego cada 5 min, con su último
manifest bueno.

Para no depender de eso:

- **VPN** (§ de arriba, gluetun): todo lo de HubPlay hacia fuera sale por
  ella, add-ons y torrents incluidos.
- **IPv6**: el bloqueo suele ser solo por IPv4 (Torrentio respondía bien
  por IPv6). Si tu red tiene IPv6, activarlo en Docker (`"ipv6": true` en
  `/etc/docker/daemon.json` y `enable_ipv6: true` en la red del compose)
  deja salir por ahí.

## 5. Que las descargas vayan más rápido

La velocidad depende sobre todo de cuánta gente comparte la fuente (los
puntos verdes de la lista) y de tu línea. Lo que se puede hacer:

- **Abrir el puerto 42069 (TCP y UDP).** Es lo que más se nota: cerrado,
  solo conecta tu servidor hacia fuera y muchos pares no pueden enviarte
  nada. El `docker-compose.yml` ya lo publica (si tu compose es de antes,
  añade `- "42069:42069/tcp"` y `- "42069:42069/udp"` en `ports`). En el
  router, redirige ese puerto a la IP del servidor (o activa UPnP: solo
  llega al router con `network_mode: host`). Admin → Fuentes dice si ya
  llegan conexiones de fuera. Con la VPN (gluetun), el puerto se abre en
  la VPN (`FIREWALL_VPN_INPUT_PORTS=42069` y el reenvío de tu proveedor).
- **Subida mientras descarga** (Admin → Fuentes): mínima (64 KB/s),
  media (1 MB/s) o sin límite. BitTorrent premia al que sube: con más, los
  pares envían más. Al acabar no se comparte nada.
- **Debrid**: lo más rápido, a la velocidad de tu línea (por ahora no se
  descarga a la biblioteca desde él).
