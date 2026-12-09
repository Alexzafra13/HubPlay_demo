package handlers

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWaitForFile_Appears(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "late.txt")

	// Sleep LEGÍTIMO (F15-1 batch 4): la unidad bajo test es
	// WaitForFile, que ESPERA la aparición de un fichero. Sin retraso
	// el fichero existe en el primer poll y no estamos testeando la
	// espera. Es el escenario "file appears late" que la función debe
	// manejar.
	go func() {
		time.Sleep(50 * time.Millisecond)
		_ = os.WriteFile(p, []byte("hi"), 0o644)
	}()

	if err := WaitForFile(context.Background(), p, 2*time.Second); err != nil {
		t.Fatalf("expected success, got %v", err)
	}
}

func TestWaitForFile_Timeout(t *testing.T) {
	p := filepath.Join(t.TempDir(), "never.txt")
	err := WaitForFile(context.Background(), p, 100*time.Millisecond)
	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}
}
