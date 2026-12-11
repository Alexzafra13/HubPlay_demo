package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"

	"hubplay/internal/audit"
	"hubplay/internal/auth"
	"hubplay/internal/clock"
	"hubplay/internal/config"
	"hubplay/internal/db"
	"hubplay/internal/domain"
)

// runResetPassword es `hubplay reset-password [--config X] <usuario>`:
// recuperar la cuenta cuando no queda ningún admin que pueda entrar. Exige
// estar en el servidor (o `docker exec`), que ya da acceso a la BD; por eso
// no abre nada nuevo. Hace lo mismo que "Reiniciar contraseña" del admin.
func runResetPassword(args []string, defaultConfig string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("reset-password", flag.ContinueOnError)
	fs.SetOutput(errOut)
	configPath := fs.String("config", defaultConfig, "path to config file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(errOut, "uso: hubplay reset-password [--config hubplay.yaml] <usuario>")
		return 2
	}
	if err := resetPassword(context.Background(), *configPath, fs.Arg(0), out); err != nil {
		fmt.Fprintf(errOut, "hubplay: %v\n", err)
		return 1
	}
	return 0
}

func resetPassword(ctx context.Context, configPath, username string, out io.Writer) error {
	// Sin config, Load usa valores por defecto y abriría (creando) una BD
	// vacía en otro sitio: mejor fallar y decir qué config se buscaba.
	if _, err := os.Stat(configPath); err != nil {
		return fmt.Errorf("no se encuentra el config %s (usa --config): %w", configPath, err)
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	if cfg.Database.Driver == db.DriverSQLite {
		if _, err := os.Stat(cfg.Database.Path); err != nil {
			return fmt.Errorf("no se encuentra la base de datos %s: %w", cfg.Database.Path, err)
		}
	}

	// Solo avisos y errores: la salida es para la persona en la terminal.
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	database, repos, err := openDatabase(databaseConfig{
		Driver: cfg.Database.Driver,
		Path:   cfg.Database.Path,
		DSN:    cfg.Database.DSN,
	}, logger)
	if err != nil {
		return err
	}
	defer database.Close() //nolint:errcheck

	user, err := repos.Users.GetByUsername(ctx, username)
	if errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("no existe el usuario %q", username)
	}
	if err != nil {
		return err
	}

	plain, err := auth.NewAccountService(repos.Users, repos.Sessions, cfg.Auth, clock.New(), logger).ResetPassword(ctx, user.ID)
	if err != nil {
		return err
	}
	audit.NewService(auditLogStore{repos.AuditLog}, logger).LogPasswordReset(ctx, nil, user.ID)

	fmt.Fprintf(out, "Contraseña temporal de %s: %s\n", user.Username, plain)
	fmt.Fprintln(out, "Al entrar se pedirá cambiarla. Sus sesiones abiertas se han cerrado.")
	return nil
}
