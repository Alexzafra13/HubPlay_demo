package provider

// Claves de proyecto que la build oficial mete con -ldflags desde los
// secretos del repo, como hace Jellyfin: así TMDb y fanart.tv funcionan
// sin que el admin cree cuentas. La clave que ponga el admin manda.
var (
	BuiltinTMDbKey   string
	BuiltinFanartKey string
)

func builtinKey(name string) string {
	switch name {
	case "tmdb":
		return BuiltinTMDbKey
	case "fanart":
		return BuiltinFanartKey
	}
	return ""
}

// HasBuiltinKey dice si el proveedor funciona sin clave del admin.
func HasBuiltinKey(name string) bool { return builtinKey(name) != "" }
