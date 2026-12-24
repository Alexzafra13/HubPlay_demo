# Panel de administración: qué hay en cada sección

**Administración** (menú de tu avatar) se organiza en cuatro grupos. En el
ordenador aparecen en un menú lateral; en el móvil, `/admin` es una lista de
secciones y cada sección tiene un enlace para volver a ella.

| Grupo | Sección | Para qué |
|---|---|---|
| Panel | **Inicio** | Salud del servidor, quién está viendo algo ahora (y cerrar su sesión), minutos vistos y lo más visto de la semana, tamaño del catálogo. |
| Contenido | **Bibliotecas** | Añadir, escanear y editar bibliotecas. En las de TV en directo, **Gestionar** abre su página: canales, guía EPG, canales sin guía o con fallos y actualizaciones automáticas. |
| | **Metadatos** | Claves de TMDb y Fanart.tv, e idioma de los metadatos. Si la imagen trae clave incluida, sale "clave incluida" y no hace falta poner otra. |
| | **Fuentes** | Add-ons de streaming (protocolo Stremio): pega la URL de su `manifest.json`. Los del fichero de configuración (Cinemeta) no se pueden quitar desde aquí. Cada fuente dice si da enlaces de un debrid o solo torrents ([fuentes-online.md](fuentes-online.md)). |
| Personas | **Usuarios** | Crear usuarios y perfiles, rol, edad máxima, acceso temporal, bibliotecas visibles, PIN. Si hay más de un administrador, también qué puede hacer cada uno. |
| | **Servidores amigos** | Conectar con otros HubPlay con un enlace. Ver [`servidores-amigos.md`](servidores-amigos.md). |
| Servidor | **Estado** | CPU, memoria, GPU, sesiones, gráficas recientes y almacenamiento. Al final, plegado, el diagnóstico del proceso. |
| | **Reproducción** | Transcodificación, aceleración por hardware, límites de sesiones y reproducción directa. Indica si FFmpeg está disponible. |
| | **Red y acceso** | URL pública, direcciones en las que responde el servidor y orígenes CORS. |
| | **Base de datos** | Copia de seguridad (descargar / restaurar) y motor actual. Cambiar de motor o migrar está en la **zona de peligro**, plegada. |
| | **Seguridad** | Registro de actividad (inicios de sesión, permisos, cambios) y claves de sesión. |
| | **Registros** | Log del servidor en directo, con filtros por nivel y búsqueda. |

## Contraseña olvidada

Si otro administrador puede entrar: **Usuarios** → menú de tres puntos del
usuario → **Reiniciar contraseña**.

Si nadie puede entrar, desde el servidor:

```bash
docker exec -it hubplay hubplay reset-password admin
```

(Sin Docker: `hubplay reset-password --config /ruta/hubplay.yaml admin`,
como el mismo usuario que ejecuta el servidor.)

Imprime una contraseña temporal una sola vez, obliga a cambiarla al entrar,
cierra las sesiones abiertas de esa cuenta y lo apunta en el registro de
actividad. Funciona con el servidor en marcha y con SQLite o Postgres. Solo
se puede usar con acceso al servidor; desde la web no hay recuperación.

## Convenciones de la interfaz

- **Un botón principal y el resto en ⋯.** Las filas de bibliotecas, usuarios
  y servidores amigos muestran la acción habitual y agrupan las demás en el
  menú **⋯**. Las acciones destructivas (Eliminar, Desconectar) van en rojo
  dentro de ese menú.
- **Ajustes como filas.** El botón **Guardar** solo aparece cuando cambias
  algo; **Por defecto** devuelve un ajuste a su valor original.
- **Zona de peligro.** Lo que puede romper el servidor está al final de la
  página, en rojo y plegado.
- **Listas largas.** Muestran una cantidad fija y paginan o cargan más bajo
  demanda:

  | Lista | Móvil | Ordenador |
  |---|---|---|
  | Registro de actividad | 10 por página | 25 por página |
  | Listas de canales | 25 y "Mostrar más" | 60 y "Mostrar más" |
  | Registros en directo | últimas 100 líneas | últimas 300 líneas |

## Añadir una lista IPTV

En **Bibliotecas → Agregar → TV en vivo** se elige la fuente:

| Fuente | Qué pide |
|---|---|
| Pública | País, categoría, idioma o región |
| M3U | La URL de la lista, o el archivo `.m3u` si te lo pasaron suelto |
| Xtream Codes | Servidor, usuario y contraseña (o pegar la URL completa) |
| HDHomeRun | La dirección del sintonizador, p. ej. `http://192.168.1.50:9995` |

La guía (EPG) es opcional en todas; con Xtream se usa la de la cuenta.
**Probar conexión** dice si la cuenta está activa y cuándo caduca, o
cuántos canales tiene el sintonizador. La contraseña no se vuelve a
mostrar: al editar, déjala vacía para conservarla.

Con Xtream entran también las **películas y series** de la cuenta: salen en
Inicio y en Descubrir para quien pueda ver esa lista. Se quitan
desmarcando "Películas y series de la cuenta" al crearla o editarla. Al
verlas, el vídeo cuenta como una conexión de la cuenta: si solo permite
una, no se puede ver un canal a la vez.

Para esconder una lista sin borrarla: menú **⋯ → Desactivar**. Deja de
verse para todos en la web y en la app, y no se actualiza; **Activar** la
devuelve con sus canales, orden y favoritos.

- **Se actualizan solas:** los canales cada 24 h y la guía cada 6 h. Se
  cambia o se apaga en la página de la biblioteca (**Gestionar**).
- **Pluto TV y Samsung TV Plus:** en **Pública** → España, además de
  TDTChannels. Gratis, con anuncios y solo en español; no son oficiales.
- **Varias listas de España a la vez:** sale primero TDTChannels, numerada
  como la tele; luego tus listas, Pluto TV (del 1000 en adelante) y Samsung
  TV Plus (del 4000). Un canal que está en varias sale una vez, en la primera
  que lo tenga; si ahí falla, lo ocultas o quitas esa lista, sale el de la
  siguiente. Un favorito no se quita nunca. En **Gestionar** se ven todos.
- **Archivo M3U:** no se actualiza solo. Si tu proveedor te pasa otro,
  súbelo desde **Editar**; se conservan favoritos y orden.
- **User-Agent:** rellénalo solo si tu proveedor lo pide. Lo que diga la
  propia lista (`#EXTVLCOPT`, `http-referrer`…) se respeta sin hacer nada.

## Orden de canales (TV en directo)

En **Bibliotecas → Gestionar → Canales**:

- **Orden estándar** numera los canales como en la tele de tu país
  (España: La 1 en el 1, La 2 en el 2, Antena 3 en el 3…). Preselecciona el
  país que más canales reconoce. Si falta un canal, su número se queda libre.
- El orden que pongas (estándar o a mano) **se conserva al actualizar los
  canales** de la lista M3U.
- **Todas las listas**, en el desplegable de arriba (sale si tienes más de
  una), ordena juntos los canales de todas: puedes poner uno de Pluto entre
  los de la TDT. Lo que ordenes luego en una sola lista cambia esos canales
  entre sí, sin mover los demás. Cada usuario tiene lo mismo para su orden
  en **TV en vivo → Personalizar**.
- **Logos de canales** busca en iptv-org los logos que falten.

## Direcciones antiguas

Los enlaces guardados siguen funcionando:

| Antes | Ahora |
|---|---|
| `/admin/system/status` | `/admin/system` (Estado) |
| `/admin/system/activity` | `/admin/dashboard` (Inicio) |
| `/admin/system/advanced` | `/admin/system/security` (Seguridad) |
| `/admin/providers` | Metadatos (antes iba dentro de Bibliotecas) |
