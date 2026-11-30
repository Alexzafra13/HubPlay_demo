# Servidores amigos: conectar tu HubPlay con el de otra persona

Dos servidores HubPlay conectados pueden ver las bibliotecas que el otro
decida compartir (películas, series y, si se permite, la TV en directo).
Cada uno elige qué comparte y puede desconectarse cuando quiera.

Todo se hace desde **Administración → Servidores amigos** y solo puede
hacerlo la cuenta principal del servidor.

---

## Cómo conectar (dos minutos)

### Si eres quien invita

1. Pulsa **Crear invitación**.
2. Copia el enlace (o enseña el código QR) y envíaselo a tu amigo por
   WhatsApp, Telegram o email.
3. Espera: cuando tu amigo lo use, aparecerá en **Tus servidores amigos**.
4. Abre el menú **⋯** de su fila → **Qué compartes** y marca las bibliotecas
   que quieres que vea.

Cada enlace **caduca en 24 horas y sirve una sola vez**. Si caduca, crea otro.

### Si te han invitado

1. Copia el enlace que te han enviado.
2. Pégalo en **Tengo una invitación**. Sirve aunque venga con texto
   alrededor ("Únete a mi HubPlay: https://…").
3. HubPlay comprueba la invitación y muestra el nombre del otro servidor
   con **Identidad verificada**.
4. Pulsa **Conectar con …** y marca qué bibliotecas tuyas puede ver.

Si alguien toca el enlace en el móvil en vez de pegarlo, se abre una página
que explica estos mismos pasos y tiene un botón para copiarlo.

---

## Requisitos de red

El servidor que **invita** tiene que ser accesible para el otro:

| Situación | ¿Funciona? | Qué hacer |
|---|---|---|
| El que invita tiene dominio o IP pública (puerto abierto o proxy inverso) | Sí | Configurar **Red y acceso → URL pública** con esa dirección (mejor con HTTPS). |
| Los dos en la misma red de casa | Sí | Nada. |
| Los dos en la misma red Tailscale | Sí | Usar la dirección de Tailscale como URL pública. |
| Los dos detrás de un router sin abrir puertos | No directamente | Uno de los dos necesita Cloudflare Tunnel, Tailscale o abrir un puerto. Ver `docs/architecture/federation.md` §2.5. |

Al crear la invitación, HubPlay avisa si la dirección del enlace es solo de
tu casa (tipo `192.168.x.x`, `localhost` o `.local`) y lleva directo a
configurar la URL pública. Si tu servidor no usa HTTPS también lo indica: la
conexión entre servidores va firmada igualmente, pero no cifrada.

---

## Mensajes que puedes ver y qué significan

| Mensaje | Causa | Solución |
|---|---|---|
| Esto no parece un enlace de invitación de HubPlay | Se pegó algo incompleto o un código suelto | Pedir el enlace completo (empieza por `http` y contiene `/join#`). |
| No se puede llegar al servidor de tu amigo | Está apagado o no es accesible desde tu red | Ver "Requisitos de red". |
| La invitación ha caducado | Pasaron más de 24 horas | Pedir una nueva. |
| Esta invitación ya se usó | Cada enlace sirve una vez | Pedir una nueva. |
| Ya estás conectado con este servidor | Ya erais amigos | Nada que hacer. |
| Este enlace lo has creado tú | Se pegó la propia invitación | Enviársela al amigo. |
| Por seguridad no se ha conectado… | El servidor que respondió **no** es el que creó la invitación | No insistir; pedir un enlace nuevo por otro canal. Puede ser un error de configuración (dominio apuntando a otro sitio) o un intento de suplantación. |

---

## Por qué es seguro sin hacer nada

El enlace lleva dentro la huella de la clave del servidor que invita. Al
pegarlo, tu servidor contacta con el del amigo y comprueba que tiene esa
clave **dos veces**: antes de enviarle ningún dato y otra vez antes de
guardar la conexión. Si no coincide, no se conecta ni se guarda nada.

Es el mismo modelo que usan Syncthing o Tailscale: el canal por el que viaja
el enlace (vuestro chat) es lo que presenta a los dos servidores, y la
comprobación que antes había que hacer a mano leyendo una huella en voz alta
la hace ahora el programa, siempre.

Para quien quiera comprobarla a mano igualmente, la huella y sus palabras
están en **Tu servidor → Detalles de seguridad**.

Después de conectar, cada petición entre servidores va firmada con su clave,
cada servidor solo ve lo que el otro comparte, y **Desconectar** (menú **⋯**
de la fila) corta el acceso al momento.

---

## Consejos

- Pon un nombre reconocible a tu servidor en **Tu servidor → Editar**
  ("Casa de Ana"): es lo que verá tu amigo al pegar tu enlace.
- Por defecto no se comparte nada: tras conectar, cada uno marca sus
  bibliotecas.
- **Actualizar nombre y foto** (menú **⋯**) trae los cambios de nombre o
  avatar que haya hecho tu amigo.

Detalles técnicos (formato del enlace, protocolo, permisos, límites por
servidor): [`docs/architecture/federation.md`](../architecture/federation.md).
