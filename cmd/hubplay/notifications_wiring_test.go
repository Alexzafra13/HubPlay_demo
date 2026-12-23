package main

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"hubplay/internal/clock"
	"hubplay/internal/event"
	"hubplay/internal/federation"
	"hubplay/internal/notification"
	"hubplay/internal/testutil"
)

// Quien mandó la invitación se entera de que su amigo la ha usado.
func TestFederationNotifications_InvitacionUsada(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	database := testutil.NewTestDB(t)
	if _, err := database.Exec("INSERT INTO users (id, username, display_name, password_hash, role) VALUES ('ana', 'ana', 'Ana', 'x', 'admin')"); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := event.NewBus(logger)
	notifs := notification.NewService(notification.NewRepository(testutil.Driver(), database, clock.New()), bus, nil, logger)
	registerFederationNotifications(ctx, bus, notifs, logger)

	bus.Publish(event.Event{Type: federation.EventInviteUsed, Data: map[string]any{
		"user_id": "ana", "peer_id": "p1", "peer_name": "Casa de Pedro",
	}})
	for range 100 {
		got, err := notifs.ListForUser(ctx, "ana", 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 1 {
			if got[0].Title != "Casa de Pedro se ha conectado" || got[0].Link != "/admin/federation" {
				t.Errorf("aviso = %+v", got[0])
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("no llegó el aviso")
}
