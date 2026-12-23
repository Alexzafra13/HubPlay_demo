package upload

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/tus/tusd/v2/pkg/filestore"
	tushandler "github.com/tus/tusd/v2/pkg/handler"

	"hubplay/internal/auth"
)

// TusdHandler envuelve un tusd handler con nuestros hooks. Cabletea:
//   - PreUploadCreateCallback → Service.PreCreate
//   - canal CompleteUploads → Service.Finish en goroutine
//   - canal TerminatedUploads → Service.Aborted
//
// El handler resultante es un http.Handler — el router chi lo monta
// bajo /api/uploads/* con la auth middleware delante para que las
// claims estén en el contexto cuando los hooks corren.
type TusdHandler struct {
	svc      *Service
	handler  *tushandler.Handler
	basePath string
}

// NewTusdHandler crea el handler tusd con la FileStore apuntando al
// staging dir del Service. basePath es el prefijo URL bajo el que se
// monta (debe terminar en "/"; tusd añade el id por su cuenta).
func NewTusdHandler(svc *Service, basePath string) (*TusdHandler, error) {
	if svc == nil {
		return nil, fmt.Errorf("nil service")
	}
	if basePath == "" {
		return nil, fmt.Errorf("basePath required")
	}

	store := filestore.New(svc.staging.Root())
	composer := tushandler.NewStoreComposer()
	store.UseIn(composer)

	th := &TusdHandler{svc: svc, basePath: basePath}

	cfg := tushandler.Config{
		BasePath:                   basePath,
		StoreComposer:              composer,
		NotifyCompleteUploads:      true,
		NotifyTerminatedUploads:    true,
		PreUploadCreateCallback:    th.preCreate,
		PreUploadTerminateCallback: th.preTerminate,
		// tusd v2.9 sigue usando golang.org/x/exp/slog en su firma,
		// distinto del stdlib log/slog del proyecto. No le pasamos
		// logger — tusd cae a su default y nuestros hooks loguean
		// vía svc.logger igualmente.
	}

	h, err := tushandler.NewHandler(cfg)
	if err != nil {
		return nil, fmt.Errorf("tusd NewHandler: %w", err)
	}
	th.handler = h

	go th.consumeCompletes()
	go th.consumeTerminations()

	return th, nil
}

// ServeHTTP delega en el handler tusd. Las rutas que tusd entiende
// dentro de basePath son:
//
//	POST   {basePath}            → crear upload
//	PATCH  {basePath}{id}        → enviar chunk
//	HEAD   {basePath}{id}        → estado
//	DELETE {basePath}{id}        → cancelar
//	OPTIONS                       → capability
func (t *TusdHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Un trozo de 8 MiB por una línea lenta tarda más que el WriteTimeout
	// del servidor: sin esto la respuesta se cortaba con los bytes ya dentro.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	t.handler.ServeHTTP(w, r)
}

// reject corta la petición con ese código. Tiene que ser un error de tusd:
// con cualquier otro responde 500 y el navegador reintenta en vano.
func reject(status int, code, msg string) error {
	return tushandler.NewError(code, msg, status)
}

// preCreate corre antes de que tusd cree el upload en disco. Extrae
// las claims del JWT, las pasa a Service.PreCreate (que reserva cuota
// + valida), y redirige el binPath del filestore a nuestro layout
// `<staging>/<userID>/<uploadID>/<sanitizedName>`.
//
// La metadata adicional que devolvemos en FileInfoChanges queda
// persistida en el .info de tusd, así que el callback de complete
// la encuentra sin tener que consultar otra estructura.
func (t *TusdHandler) preCreate(hook tushandler.HookEvent) (tushandler.HTTPResponse, tushandler.FileInfoChanges, error) {
	fail := func(err error) (tushandler.HTTPResponse, tushandler.FileInfoChanges, error) {
		return tushandler.HTTPResponse{}, tushandler.FileInfoChanges{}, err
	}
	claims := auth.GetClaims(hook.Context)
	if claims == nil || claims.UserID == "" {
		return fail(reject(http.StatusUnauthorized, "UNAUTHORIZED", "authentication required"))
	}
	// tusd genera el id después de este hook: aquí llega vacío, así que lo
	// ponemos nosotros porque la carpeta de la subida lleva su nombre.
	uploadID := RandomID()
	md := hook.Upload.MetaData
	in := PreCreateInput{
		UserID:        claims.UserID,
		UploadID:      uploadID,
		OriginalName:  md["filename"],
		Size:          hook.Upload.Size,
		LibraryIDHint: md["library_id"],
		Subpath:       md["subpath"],
		Overwrite:     md["overwrite"] == "true",
	}
	res, err := t.svc.PreCreate(hook.Context, in)
	if err != nil {
		return fail(reject(http.StatusForbidden, "UPLOAD_REJECTED", err.Error()))
	}

	// Sin esto tusd escribiría en `<root>/<id>` plano y la pipeline tendría
	// que adivinar dónde lo dejó.
	uploadDir, err := t.svc.staging.UploadDir(claims.UserID, uploadID)
	if err != nil {
		t.svc.PreCreateRollback(hook.Context, claims.UserID, in.Size)
		return fail(err)
	}
	binPath := filepath.Join(uploadDir, res.SanitizedName)

	// Replicamos la metadata del cliente + añadimos lo que la pipeline
	// necesita post-finish (user, started_at, sanitized_name). Si NO
	// rellenamos el campo MetaData de FileInfoChanges, tusd CONSERVA
	// la metadata original — así que aquí lo poblamos completo para
	// que el consumer del CompleteUploads no tenga que volver a inferir.
	now := t.svc.clock.Now().UTC().Format(time.RFC3339Nano)
	return tushandler.HTTPResponse{}, tushandler.FileInfoChanges{
		ID: uploadID,
		Storage: map[string]string{
			"Type": "filestore",
			"Path": binPath,
		},
		MetaData: tushandler.MetaData{
			"filename":       md["filename"],
			"sanitized_name": res.SanitizedName,
			"library_id":     md["library_id"],
			"subpath":        md["subpath"],
			"overwrite":      strconv.FormatBool(res.Overwrite),
			"user_id":        claims.UserID,
			"started_at":     now,
		},
	}, nil
}

// preTerminate: el id es aleatorio y no hace falta mirar de quién es. Con
// todos los bytes dentro ya no se cancela: Finish está con el fichero, y
// entre los dos devolvían la cuota dos veces.
func (t *TusdHandler) preTerminate(hook tushandler.HookEvent) (tushandler.HTTPResponse, error) {
	if auth.GetClaims(hook.Context) == nil {
		return tushandler.HTTPResponse{}, reject(http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
	}
	if hook.Upload.Offset >= hook.Upload.Size {
		return tushandler.HTTPResponse{}, reject(http.StatusConflict, "UPLOAD_COMPLETE", "upload already complete")
	}
	return tushandler.HTTPResponse{}, nil
}

// consumeCompletes lanza el pipeline de cada subida completa en su propia
// goroutine: un ffprobe lento no retrasa las demás. tusd ya respondió al
// cliente; el progreso le llega por SSE.
func (t *TusdHandler) consumeCompletes() {
	for evt := range t.handler.CompleteUploads {
		go t.runFinish(evt)
	}
}

func (t *TusdHandler) runFinish(evt tushandler.HookEvent) {
	// La petición HTTP ya terminó: el pipeline va con su propio contexto.
	t.svc.Finish(context.Background(), finishInput(evt.Upload, t.svc.staging.Root()))
}

// consumeTerminations drena el canal de DELETE: el cliente abortó.
func (t *TusdHandler) consumeTerminations() {
	for evt := range t.handler.TerminatedUploads {
		go func() {
			in := finishInput(evt.Upload, t.svc.staging.Root())
			t.svc.Aborted(context.Background(), in)
		}()
	}
}

// finishInput saca de la metadata del .info lo que guardó preCreate.
func finishInput(info tushandler.FileInfo, stagingRoot string) FinishInput {
	md := info.MetaData
	started, _ := time.Parse(time.RFC3339Nano, md["started_at"])
	binPath := info.Storage["Path"]
	if binPath == "" {
		binPath = filepath.Join(stagingRoot, info.ID)
	}
	return FinishInput{
		UserID:        md["user_id"],
		UploadID:      info.ID,
		OriginalName:  md["filename"],
		SanitizedName: md["sanitized_name"],
		LibraryIDHint: md["library_id"],
		Subpath:       md["subpath"],
		Overwrite:     md["overwrite"] == "true",
		Size:          info.Size,
		SourcePath:    binPath,
		StartedAt:     started,
	}
}
