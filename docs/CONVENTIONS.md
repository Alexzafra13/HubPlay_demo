# Convenciones y decisiones

Reglas que el código ya sigue. Si una no coincide con la realidad, gana
el código y se corrige aquí. Cada regla: qué hacer y, si no es obvio, por
qué.

## Cómo trabajar

- **Empírico > especulativo.** Bug verificado → arreglo inmediato con test
  que falle sin el arreglo. Caso límite hipotético → no se añade código
  defensivo hasta verlo. Estructura (UNIQUE, CHECK, tipo) antes que
  código de recuperación. Sin abstracciones que nadie necesita aún.
- **Cada arreglo con su test**, y comprobar que el test falla sin el
  arreglo (si pasa igual, el test no prueba nada: cambiarlo).
- Antes de subir: `go build ./... && go vet ./... && go test ./...`
  **completo** (los tests de drift de OpenAPI y sqlc solo saltan así) y,
  si se toca la web, `tsc -b`, `pnpm test --run`, `knip`, `eslint`.
- No mergear sin el CI terminado en verde.
- Commits cortos y descriptivos; un commit de formato (`gofmt -w`) nunca
  mezclado con trabajo real.

## Go

- **Capas:** handler (fino) → servicio → repo → sqlc. Los handlers no
  hablan con la BD salvo a través de un repo.
- **Errores:** `domain.AppError` y sentinels de `internal/domain`,
  comparados con `errors.Is`. Envolver con `fmt.Errorf("op: %w", err)`.
  `sql.ErrNoRows` → `domain.ErrNotFound` en el repo.
- **Respuestas:** siempre por los helpers de `internal/api/handlers`
  (`RespondData`, `RespondError`, `HandleServiceError`), con sobre
  `{"data"}`/`{"error"}`. El handler construye su propio mapa de
  respuesta; nunca serializa structs de BD (pueden llevar secretos).
- **Anti-ciclos:** la interfaz va en el paquete que la consume (estrecha,
  solo lo que usa). Observabilidad por *sink*: el paquete declara su
  interfaz de métricas con `noop` por defecto y `observability` la
  implementa; nunca importar `observability` desde `stream`, handlers, etc.
- **Seams de test:** `var timeNow = time.Now` o `clock.Clock` inyectado;
  nada de `time.Sleep` en tests: canal de aviso + deadline.
- **Event bus:** `Subscribe` devuelve `func()`; quien tenga ciclo de vida
  (SSE, jobs) debe llamarlo al terminar.
- **Logs (slog):** `Info` = eventos esperados (arranque, mutaciones);
  `Warn` = algo raro recuperable; `Error` = fallo que alguien debe mirar;
  `Debug` = rutas calientes y fallos fail-soft. Sub-logger con
  `logger.With("module", …)`. Nunca secretos ni tokens en logs.
- **Comentarios en español**, identificadores en inglés. Cortos (1–3
  líneas), explican el *por qué*. Sin historia del fichero ni
  alternativas descartadas (eso va al commit). Solo donde hacen falta:
  nada que repita el nombre, el tipo o lo que el código ya dice. Que
  suenen escritos por una persona, no un párrafo de documentación.
- **Ficheros grandes:** se trocean por responsabilidad cuando cuesta
  navegarlos, no por número de líneas.

## Base de datos

- Queries en `internal/db/queries/*.sql` **y** `queries-postgres/*.sql`
  (los dos dialectos siempre a la par, igual que `migrations/sqlite` y
  `migrations/postgres`). `make sqlc` y commitear lo generado.
- Trampas de sqlc: comentarios SQL **solo ASCII** (un acento desplaza el
  parser y trunca queries); nada de `?` dentro de `NOT (…)` (reescribir
  con De Morgan); `?` posicional, no `sqlc.arg()`; alias en subqueries de
  la misma tabla. Lo que sqlc no traga vive como SQL a mano en el repo
  con un comentario del porqué.
- Repos: alias `type X = sqlc.X` si los campos coinciden 1:1; si no,
  struct propio + conversión en el repo. Features con persistencia propia
  (`federation/storage`, `notification`) tienen su repo dentro del paquete
  y no exponen tipos sqlc.
- **Acceso a contenido:** toda query que junte items de varias bibliotecas
  incluye `visibleTo` (`internal/db/visibility.go`: biblioteca y edad); para
  un item suelto, `CanSeeItem`. Los grants se guardan contra el titular,
  nunca contra un perfil.
- Escrituras concurrentes en SQLite: DSN con `_txlock=immediate` (si no,
  dos transacciones de escritura chocan con `SQLITE_BUSY` sin esperar).
- Texto de usuario **nunca** crudo en un lenguaje de consulta (FTS5
  `MATCH`, `to_tsquery`): sanear en la frontera, en todos los dialectos.
- Un listado que ve el usuario filtra `is_available`: lo que ya no está en
  disco se conserva (historial) pero no se enseña ni se cuenta.
- Datos de fuera (TMDb, imágenes): primero pedir, después sustituir. Nunca
  borrar antes: si el proveedor falla se queda lo que había.

## Seguridad

- **SSRF:** toda descarga de URL externa pasa por los clientes seguros de
  `imaging` (valida IP en cada redirección, tamaño y tipo). Pendiente:
  validar la IP en el `Dial` (DNS rebinding).
- **Rutas:** validar que un path está dentro de su raíz con
  `EvalSymlinks` antes de `filepath.Rel`; ids en nombres de fichero con
  `IsSafePathSegment`. Una ruta que apunta a algo que ya existe se valida
  sin reescribirla (`upload.CleanSubpath`); solo se sanea el nombre nuevo.
- **IP del cliente:** siempre `handlers.ClientIP(r)`; nunca leer
  `X-Forwarded-For` a mano. El middleware solo lo cree si quien conecta
  está en `trusted_proxies`.
- **Claves en URLs:** el error de una petición cuya URL lleva una clave
  (`?apikey=`, `?api_key=`) se envuelve con `logging.RedactURLError`
  antes de loguearlo o devolverlo: `*url.Error` incluye la URL entera.
- **Auth:** el rol, la sesión y el estado de la cuenta (`checkAccount`, que
  mira también al titular de un perfil) se leen de BD en cada request;
  cambiar la clave cierra las demás sesiones; login no revela si la cuenta
  existe o está desactivada.
- **Permisos:** las rutas usan `Permissions.Require(…)`, no el rol; tocar la
  cuenta de alguien, `RequireManageAccount` (las de otros admins, solo el
  propietario). Lo que cambia el servidor entero (ajustes, fuentes, canales
  de HubPlay TV, copias, amigos), `RequireOwner`. En la web, `useCan`.
- **Subidas:** `can_upload` es para añadir; lo que ya hay en la biblioteca
  (borrar, renombrar, pisar) pide `can_manage_libraries`.
- **Ajustes que se escriben desde la API:** lista blanca explícita
  (`switch`), nunca un registro dinámico de claves.
- gosec en CI a severidad alta; exclusiones (G104, G304, G703) en
  `.golangci.yml` con el motivo al lado.

## ffmpeg y procesos

- Prototipar la receta de ffmpeg a mano y validarla con ffprobe antes de
  codificarla; fijarla con tests de integración con ffmpeg real.
- Leer stderr de ffmpeg con pipe propio (`os.Pipe`) si su contenido
  decide algo: `cmd.StderrPipe()` + `Wait()` pierde líneas.
- Directorio de trabajo versionado por arranque para procesos efímeros
  (evita que un respawn pise al anterior).
- HW accel: `-hwaccel <tipo>` en la entrada + encoder HW; sin
  `-hwaccel_output_format` ni filtros de escala HW.

## Configuración

- YAML + `HUBPLAY_*` para lo que necesita reinicio (puertos, BD, rutas,
  secreto inicial). Preferencias cambiables en caliente en `app_settings`.
- El YAML solo expande `${VAR}`: un `$` suelto es literal (contraseñas,
  DSN). Una `HUBPLAY_*` que no se entiende impide arrancar; los
  booleanos van con `strconv.ParseBool`.
- Imágenes: siempre descargadas a disco; al cliente nunca se le da una
  URL externa. Una imagen elegida a mano queda bloqueada frente a
  refrescos automáticos.

## Frontend

- Un solo cliente HTTP (`web/src/api/client.ts`); el refresh de token se
  deduplica ahí.
- React Compiler activo: sin `useMemo`/`useCallback` manuales; estados
  derivados en render, no en `useEffect`.
- El compilador se salta en silencio lo que no entiende (con Babel 8, todo
  componente con valores por defecto) y calcula mal `ref.current++` dentro
  de una expresión: sumar en una línea aparte.
- i18n: claves en `es` **y** `en` siempre, cada una en su idioma
  (`i18n/keys.test.ts` lo vigila). `defaultValue` no la sustituye: sale en
  español también con la web en inglés.
- Acción sin formulario (interruptor, borrar, reordenar): `mutate` y
  `<MutationError of={[…]} />`; con `mutateAsync` suelto el fallo no se ve.
- Secciones de admin: el permiso va en `needs` de `adminNav.ts`, el mismo
  que pide el servidor.
- Tests con Vitest + Testing Library: con temporizadores falsos usar
  `fireEvent`, no `user-event` (se cuelga). Fixtures con la forma del
  **wire**, no del tipo TS.
- Cambios visuales: comprobarlos en navegador real (jsdom no ve layout).
- `knip` en 0: nada de código muerto.
- Cristal: cajas con `GlassPanel`, menús con `GlassMenu`, desplegables
  con `GlassSelect` (nunca `<select>` suelto), casillas e
  interruptores con `GlassCheckbox`/`GlassSwitch`; nada de bordes en los
  menús. Nunca `live` en el cristal (hilo principal al 100 %). Todo
  cristal nuevo se mide (pintadas de WebGL con `drawImage` y CPU con CDP,
  Chromium con swiftshader) en PC y en móvil; si pesa en táctil, CSS; si
  la caja es alta y el fondo liso, `GlassPanel flat` (sin desenfoque).
- `backdrop-filter` en un contenedor ancla a él los hijos `fixed` y deja
  sin vídeo el desenfoque de los de dentro: si lleva menús dentro, el
  cristal va en una capa hermana detrás (`absolute -z-10`, con `isolate`).
- Una caja con scroll no pasa bajo cristal WebGL (p. ej. `MobileTabBar`):
  el cristal se redibuja en cada frame del scroll (en la parrilla de TV, de
  60 a 25 fps en móvil).
- `sticky` dentro de algo recortado: `overflow-clip`, no `hidden` (crea
  caja de scroll y anula el sticky). Cada `sticky` es una capa: en
  listas largas solo en los elementos que lo necesitan en ese momento (la
  parrilla de TV con uno por celda pasaba del 10 al 50 % de CPU).
- Tarjetas con imagen: al pasar el ratón crece el marco entero
  (`card-lift`), nunca la imagen dentro (le corta los bordes; un test lo
  vigila). La fila con scroll deja 12 px alrededor para que quepa. Anchos
  de las filas de Inicio: `components/home/railSizes.ts`.
- Altura de pantalla con `min-h-viewport` (`100dvh`), no `min-h-screen`:
  en iPhone `100vh` cuenta las barras y hace scroll (un test lo vigila).
- Mutaciones que arrancan al montar una página lazy: `mutateAsync`; los
  `onSuccess` pasados a `mutate` se pierden dentro de Suspense.
- Formularios: leer los campos del `<form>` al enviar si el navegador
  puede autorrellenarlos (el autorrelleno de iOS no lanza `input`).
- Preferencias del usuario: sin toasts; sin megamenús ni filas de
  etiquetas en la navegación (gusta el estilo Netflix/Apple TV); en
  Películas/Series nada de género, orden ni filtros, solo lupa y vista.
- Cajas de texto atadas a la URL: texto en estado propio. El router
  actualiza la URL en una transición y, leyendo de ella, se pierden letras.

## Entorno

- Go: versión de `go.mod` (`GOTOOLCHAIN=auto` la descarga). Mantenerla en
  una versión con soporte: una sin parches acumula CVEs de stdlib.
- `golangci-lint` v2.16.0, compilado con Go ≥ el de `go.mod`.
- `-race` necesita CGO (en Linux/CI sí; en Windows sin gcc, no).
- Tests contra Postgres: `HUBPLAY_TEST_DRIVER=postgres
  HUBPLAY_TEST_POSTGRES_DSN=postgres://…/postgres go test ./...`. En el
  contenedor de Claude hay Postgres 16 (`/usr/lib/postgresql/16/bin`):
  `initdb` y `pg_ctl` como usuario `postgres` en un dir suyo.
- Base de datos en tests: siempre `testutil.NewTestDB`, que copia una
  plantilla ya migrada (migrar en cada test eran 2 s con `-race`). Hashes
  de contraseña con coste 4.
- CI: cada trabajo de Go con su caché (`.github/actions/setup-go`). La de
  `setup-go` es una para todos y se guardaba casi vacía.
- Windows: Go por zip en `~/sdk/go`; `CI=true pnpm install
  --frozen-lockfile`; `gofmt -l` da ruido por CRLF (usar `gofmt -d` sobre
  los ficheros tocados).
- `gofmt -l internal/` lista ~145 ficheros por listas en doc-comments
  (gofmt ≥1.19). El CI no lo exige; si se limpia, en un commit aparte.
