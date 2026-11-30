package iptv

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// redactURL deja una URL de IPTV apta para logs y mensajes de error:
// esquema, host y último tramo de la ruta. Las listas tipo Xtream llevan
// usuario y clave en la query (get.php?username=…&password=…) o en la ruta
// (/live/<usuario>/<clave>/123.ts), y acababan en los logs.
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "[url]"
	}
	out := u.Scheme + "://" + u.Host
	path := strings.Trim(u.Path, "/")
	if path == "" {
		return out
	}
	if i := strings.LastIndex(path, "/"); i >= 0 {
		return out + "/…/" + path[i+1:]
	}
	return out + "/" + path
}

// redactNetErr quita la URL completa de un *url.Error (la lleva el error de
// http.Client.Do) dejando la operación y la causa.
func redactNetErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("%s %s: %w", ue.Op, redactURL(ue.URL), ue.Err)
	}
	return err
}
