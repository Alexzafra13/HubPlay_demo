package main

import (
	"context"
	"log/slog"

	"hubplay/internal/event"
	"hubplay/internal/federation"
	"hubplay/internal/notification"
)

// registerFederationNotifications avisa a quien mandó una invitación de que
// su amigo ya se ha conectado: ocurre en el otro servidor y aquí no se veía
// sin entrar a mirar. Vive en la composition root para que federation y
// notification no se conozcan.
func registerFederationNotifications(ctx context.Context, bus *event.Bus, notifs *notification.Service, logger *slog.Logger) {
	unsub := bus.Subscribe(federation.EventInviteUsed, func(e event.Event) {
		userID, _ := e.Data["user_id"].(string)
		peerID, _ := e.Data["peer_id"].(string)
		name, _ := e.Data["peer_name"].(string)
		if _, err := notifs.Create(ctx, userID, notification.KindInviteUsed,
			name+" se ha conectado", "Ha usado tu invitación. Elige qué bibliotecas le compartes.",
			"/admin/federation", map[string]string{"peer_id": peerID}); err != nil {
			logger.Warn("notifications: invite used", "err", err)
		}
	})
	go func() {
		<-ctx.Done()
		unsub()
	}()
}
