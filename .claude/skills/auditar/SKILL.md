---
name: auditar
description: Audita un área de HubPlay midiendo, sin cambiar código, y deja los hallazgos ordenados por impacto. Áreas - rendimiento, reproduccion, ffmpeg, errores, bd, pesos, dependencias, codigo, seguridad, resistencia, logs, ux, tv.
argument-hint: "[área]"
disable-model-invocation: true
---

# Auditar HubPlay

Área pedida: `$ARGUMENTS`. Si no viene ninguna, enseña la tabla y pregunta
cuál. **Una por sesión**: con varias a la vez no se profundiza en ninguna.

## Reglas

1. **Solo medir.** No se cambia código ni configuración hasta que el usuario
   elija qué arreglar.
2. Antes: leer `docs/STATUS.md` y `docs/CONVENTIONS.md`. Lo que ya esté
   apuntado o decidido ahí no es un hallazgo nuevo.
3. Medir la versión actual: comprobar qué versión corre y compararla con
   `main`. Si es vieja, decirlo antes de seguir.
4. Cada hallazgo lleva su prueba (medida, orden ejecutada o `fichero:línea`).
   Lo que no se haya podido comprobar va aparte, como sospecha.
5. El servidor de casa tiene datos reales:
   - `hpseed` escribe en la base de datos: **nunca contra la real**. Para
     datos de prueba, otro contenedor con otra carpeta `config` y otro puerto.
   - Preguntar antes de activar `pprof`, reiniciar o lanzar carga, y dejarlo
     todo como estaba al acabar.
   - No copiar en la respuesta claves, tokens ni URLs de listas.

## Áreas

| Área | Qué mirar | Con qué | Dónde |
|---|---|---|---|
| `rendimiento` | CPU, RAM y tiempos (p50/p95) en reposo, navegando y con 1 y 3 reproducciones; fugas tras una hora | `docs/operations/perf-measurement.md`, `docker stats` | PC |
| `reproduccion` | Arranque < 3 s y saltos < 2 s (pilar 2 del ROADMAP), por tipo: directo, remux, conversión, online, canal | `scripts/seek-check.py`, logs, ficheros reales | PC |
| `ffmpeg` | Ver "ffmpeg" abajo | `ffmpeg -benchmark`, `nvidia-smi`/`intel_gpu_top`, `scripts/seek-check.py` | Recetas, nube; gráfica, PC |
| `errores` | Ver "Códigos de error" abajo | Servidor de mentira que devuelve cada código, tests | Nube |
| `bd` | Consultas lentas, índices que faltan o sobran, consultas repetidas en bucle, tamaño y crecimiento | `EXPLAIN QUERY PLAN` sobre una **copia** de la base de datos | PC |
| `pesos` | Imagen Docker por capas, binario, JS por página, carpetas de caché que crecen sin límite | `docker history`, `dive`, `pnpm build`, Lighthouse | Nube; caché, PC |
| `dependencias` | Sin uso, abandonadas, duplicadas, con fallos conocidos, licencias; cuáles se podrían quitar | `govulncheck`, `go mod why`, `pnpm outdated`, `pnpm licenses list`, `knip` | Nube |
| `codigo` | Duplicados, código muerto, funciones largas, capas que se saltan, zonas sin tests. Por módulo (`codigo stream`) | `deadcode`, `gocyclo`, `dupl`, `go test -cover`, React Doctor | Nube |
| `seguridad` | Permisos por ruta, límite de edad, SSRF, rutas de ficheros, secretos en logs, exposición a internet | `/security-review`, `gosec` a nivel medio, Trivy | Nube |
| `resistencia` | Disco lleno, corte a mitad, sin internet, NAS desmontado, TMDb caído, restaurar una copia **de verdad** | Contenedor aparte, nunca el real | PC |
| `logs` | Ver "Logs entendibles" abajo | Panel Registros, `docker logs` | PC |
| `ux` | Recorrido de alguien nuevo: instalar, primera biblioteca, ver algo, un error. Móvil, teclado, lector de pantalla, textos `es`/`en` | Playwright con capturas, axe, `.claude/skills/accessibility` | Nube |
| `tv` | Fluidez, arranque, memoria, peso del APK, mando | Repo `Hubplay_Demo_Android`, `tools/tvperf`, su §0 | PC con la tele |

"Nube" vale también en el PC; "PC" necesita el servidor, el disco y la
gráfica reales. Instalar las herramientas que falten fuera del repo.

### ffmpeg

Primero el inventario: `grep -rn "exec.Command" --include=*.go internal`.
Están la reproducción (`internal/stream`), los canales
(`internal/iptv/transmux_args.go`), lo online (`internal/torrentstream`) y
los trabajos de fondo (miniaturas, subtítulos, intros, créditos,
keyframes). Para cada uno:

- **No trabajar de más:** ¿se podía ver en directo o copiar?, ¿se convierte
  solo lo necesario (audio sí, vídeo no)?, ¿se lee el fichero una sola vez?
- **Gráfica de punta a punta:** decodificar, escalar, HDR y codificar sin
  bajar los fotogramas a memoria normal. Medir antes y después: fps, CPU y
  vatios.
- **Calidad:** bitrate y `-maxrate` puestos en *cada* codificador (x264,
  NVENC, VAAPI, QSV), HDR, entrelazado, fps y audio 5.1. Comparar con VMAF,
  no a ojo.
- **Segmentos:** duración real frente a la declarada a 23,976, 24, 25, 29,97,
  30, 50 y 60 fps.
- **Buen vecino:** los de fondo con `procutil.Background`, hilos y tiempo
  limitados, y parados o en espera mientras alguien ve algo.
- **Que no se quede colgado:** al cerrar, al saltar y al apagar no quedan
  procesos ni carpetas; si falla la gráfica, sigue por CPU y se avisa.
- **Las dos versiones de ffmpeg:** la de la imagen normal y la de `hwaccel`.

Comparar cada receta con la documentación de ffmpeg de esa versión, no de
memoria. Lo que ya lleva un comentario que explica por qué está así solo se
cambia con una medida que lo contradiga.

### Códigos de error

Tres tramos, y en cada uno la misma pregunta: ¿el código dice la verdad y
quien lo recibe hace lo correcto (reintentar, avisar o parar)?

1. **Lo que nos contestan** (listas de TV, TMDb, add-ons, amigos). Probar
   401, 403, 404, 408, 410, 429 con `Retry-After`, 456/458, 5xx, 200 con una
   página HTML, redirección en bucle, corte a mitad y sin respuesta.
2. **Lo que contestamos** (`domain.AppError`): 400 petición mala, 401 sin
   sesión, 403 sin permiso, 404 no existe, 409 choca, 429 y 503 con
   `Retry-After`, 502/504 si falla otro. 500 solo si es culpa nuestra.
   Siempre con el sobre `{"error":{"code"}}` y sin rutas ni claves.
3. **Lo que hacen la web y la app de TV:** un texto por causa, en `es` y
   `en`, con qué hacer. No reintentar lo que no va a cambiar.

Entregar una tabla: situación → código que llega → código que damos → qué ve
la persona.

### Logs entendibles

Un registro sirve si quien administra sabe **qué ha pasado, a qué afecta y
qué hacer**. Mirar:

- Lo que sale en un día normal: ¿ruido que se repite?, ¿avisos (`Warn`) que
  no piden nada?, ¿errores que en realidad son normales?
- Provocar fallos corrientes (lista de TV caída, carpeta que no está, clave
  de TMDb mala, disco lleno) y ver si el registro lo explica.
- Mensajes sin contexto: falta el título, el canal o el usuario.
- Mezcla de idiomas. Cómo se quiere resolver: ROADMAP → "App completa".

## Resultado

En la respuesta, como mucho 10 hallazgos, de más a menos impacto:

| # | Qué pasa y cuánto (medido) | Causa (`fichero:línea`) | Arreglo | Esfuerzo | Riesgo |
|---|---|---|---|---|---|

Después: sospechas sin comprobar, qué está bien y no merece tocarse, y qué no
se pudo medir y por qué. Terminar preguntando cuáles arreglar.

Los que el usuario acepte van a `docs/STATUS.md` → "Revisión del proyecto",
una línea cada uno con su medida. No crear un documento de auditoría. Al
arreglar: un cambio por hallazgo, con su test y la misma medida antes y
después.
