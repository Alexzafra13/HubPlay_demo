package api

import (
	"github.com/go-chi/chi/v5"

	authhandler "hubplay/internal/api/handlers/auth"
	"hubplay/internal/api/handlers/users"
	authmodel "hubplay/internal/auth/model"
)

// mountUsers registra /users/*. Casi todo exige can_manage_users y, además,
// poder gestionar ESA cuenta (User.CanManageAccount): un admin secundario no
// toca al propietario ni a otros admins.
func mountUsers(
	r chi.Router,
	authHandler *authhandler.AuthHandler,
	userHandler *users.UserHandler,
	deps Dependencies,
) {
	perms := deps.Auth.Permissions
	permHandler := users.NewPermissionsHandler(deps.Auth.UserRepo, deps.Infra.Audit, deps.Infra.Logger)

	r.Route("/users", func(r chi.Router) {
		r.Use(perms.Require(authmodel.PermManageUsers))
		r.Get("/", userHandler.List)
		// Crear un admin, o un perfil en la cuenta de otro admin, lo
		// comprueba el handler: depende del cuerpo.
		r.Post("/", authHandler.Register)
		r.Get("/{id}/library-access", userHandler.GetLibraryAccess)
		r.Get("/{id}/permissions", permHandler.GetPermissions)

		r.Group(func(r chi.Router) {
			r.Use(perms.RequireManageAccount)
			r.Delete("/{id}", userHandler.Delete)
			r.Post("/{id}/reset-password", authHandler.ResetPassword)
			r.Put("/{id}/content-rating", authHandler.SetContentRating)
			r.Put("/{id}/active", userHandler.SetActive)
			r.Put("/{id}/access", userHandler.SetAccess)
			r.Put("/{id}/library-access", userHandler.SetLibraryAccess)
			r.Put("/{id}/upload", userHandler.SetUpload)
			// Crea una biblioteca livetv visible solo para esta cuenta.
			r.Post("/{id}/iptv-libraries", userHandler.CreatePersonalIPTV)
		})

		// El rol, solo el propietario; can_manage_admins cambia las
		// casillas de quien ya es admin.
		r.With(perms.RequireOwner).Put("/{id}/role", userHandler.SetRole)
		r.With(perms.Require(authmodel.PermManageAdmins)).Put("/{id}/permissions", permHandler.PutPermissions)
	})

	// Sin can_manage_users: también pueden uno mismo y el titular de la
	// cuenta con sus perfiles.
	r.Group(func(r chi.Router) {
		r.Use(perms.RequireManageAccount)
		r.Put("/users/{id}/pin", authHandler.SetPIN)
		r.Put("/users/{id}/display-name", userHandler.SetDisplayName)
		r.Put("/users/{id}/avatar-color", userHandler.SetAvatarColor)
	})
	// Lo ve cualquiera con sesión (selector de perfil, barra superior).
	r.Get("/users/{id}/avatar", userHandler.ServeUserAvatar)
}
