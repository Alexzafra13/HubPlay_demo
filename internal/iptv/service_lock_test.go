package iptv

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"hubplay/internal/db"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

// The EPG refresh used to have no per-library lock, so two concurrent calls
// would race on ReplaceForChannel for every matched channel. This test does
// NOT exercise the DB layer (that needs a real sqlite + migrations); it
// reaches into Service.refreshes directly to prove the gate works.

func TestService_RefreshEPG_SecondCallIsRejectedWhileFirstRuns(t *testing.T) {
	database := testutil.NewTestDB(t)
	repos := db.NewRepositories(testutil.Driver(), database)

	// The slow server signals when the first request arrives (= the lock
	// is held) and blocks until we release it, replacing the old
	// time.Sleep synchronization.
	// Con hueco: si el servidor avisa antes de que el test escuche, el
	// aviso no se pierde (se perdía, el test se rendía a los 5 s y, con el
	// servidor bloqueado, slow.Close colgaba la suite 10 min).
	firstRequestArrived := make(chan struct{}, 1)
	releaseServer := make(chan struct{})
	var release sync.Once
	releaseAll := func() { release.Do(func() { close(releaseServer) }) }
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case firstRequestArrived <- struct{}{}:
		default:
		}
		<-releaseServer
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<?xml version="1.0"?><tv></tv>`))
	}))
	defer slow.Close()
	defer releaseAll() // antes que Close, también si el test falla

	// Unblock loopback for the duration of this test — the proxy-security
	// guard is not involved here but the EPG fetcher still hits 127.0.0.1.
	unblockLoopback(t)

	lib := &librarymodel.Library{
		ID: "lib-1", Name: "L1", ContentType: "livetv", ScanMode: "manual",
		EPGURL:    slow.URL,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := repos.Libraries.Create(context.Background(), lib); err != nil {
		t.Fatalf("seed library: %v", err)
	}

	svc := NewService(repos.Channels, repos.EPGPrograms, repos.Libraries,
		repos.ChannelFavorites, repos.ChannelOrder, repos.LibraryChannelOrder, repos.LibraryEPGSources, repos.ChannelOverrides, repos.ChannelLogoOverrides,
		repos.ChannelWatchHistory,
		slog.New(slog.NewTextHandler(new(discard), nil)))

	var wg sync.WaitGroup
	var firstErr, secondErr error
	var firstCount, secondCount int
	wg.Add(1)
	go func() {
		defer wg.Done()
		firstCount, firstErr = svc.RefreshEPG(context.Background(), "lib-1")
	}()

	// Wait until the first refresh hits the server (= lock is held).
	select {
	case <-firstRequestArrived:
	case <-time.After(5 * time.Second):
		t.Fatal("first refresh did not reach the server in time")
	}
	secondCount, secondErr = svc.RefreshEPG(context.Background(), "lib-1")

	// Let the server finish so the first goroutine can complete.
	releaseAll()
	wg.Wait()

	if secondErr == nil {
		t.Errorf("second concurrent EPG refresh should fail, got nil (count=%d)", secondCount)
	} else if !strings.Contains(secondErr.Error(), "already in progress") {
		t.Errorf("expected 'already in progress' error, got %v", secondErr)
	}
	if firstErr != nil {
		t.Logf("first refresh returned err (expected — empty XMLTV): %v", firstErr)
	}
	_ = firstCount
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }
