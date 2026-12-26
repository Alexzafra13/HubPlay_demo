package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

// Save guarda en el YAML esas secciones de cfg ("database"...). Lo demás del
// fichero se respeta, con sus comentarios y sus ${VAR}: guardarlo entero
// dejaba escritas las claves. Si no hay fichero se crea con todo.
//
// Escribe en un temporal y renombra: un corte a mitad dejaría un YAML que no
// arranca. Modo 0600, que lleva secretos.
func Save(cfg *Config, path string, sections ...string) error {
	data, err := merged(cfg, path, sections)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".hubplay.yaml.*")
	if err != nil {
		return fmt.Errorf("creating temp file: %w", err)
	}
	defer os.Remove(tmp.Name()) //nolint:errcheck // si todo va bien ya está renombrado

	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Chmod(0o600), tmp.Close()); err != nil {
		return fmt.Errorf("writing temp file: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("renaming temp file: %w", err)
	}
	return nil
}

func merged(cfg *Config, path string, sections []string) ([]byte, error) {
	var all yaml.Node
	if err := all.Encode(cfg); err != nil {
		return nil, fmt.Errorf("marshalling config: %w", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("reading config: %w", err)
	}
	var file yaml.Node
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("parsing config: %w", err)
	}
	if len(file.Content) == 0 || file.Content[0].Kind != yaml.MappingNode { // no hay o está vacío
		return yaml.Marshal(&all)
	}

	doc := file.Content[0]
	for _, name := range sections {
		set(doc, name, child(&all, name))
	}
	// La clave de las sesiones que se generó al arrancar.
	auth := child(doc, "auth")
	if auth == nil || auth.Kind != yaml.MappingNode {
		set(doc, "auth", child(&all, "auth"))
	} else if key := child(auth, "jwt_secret"); key == nil || expandEnvRefs(key.Value) == "" {
		set(auth, "jwt_secret", child(child(&all, "auth"), "jwt_secret"))
	}
	return yaml.Marshal(&file)
}

func child(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func set(m *yaml.Node, key string, value *yaml.Node) {
	if old := child(m, key); old != nil {
		*old = *value
		return
	}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, value)
}
