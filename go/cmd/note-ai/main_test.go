package main

import (
	"os"
	"path/filepath"
	"testing"

	"noteai/internal/dataformat"
)

func TestEnsureDataFormatInitializesFreshDir(t *testing.T) {
	dataDir := t.TempDir()
	if err := ensureDataFormat(dataDir); err != nil {
		t.Fatalf("fresh dir should initialize: %v", err)
	}
	marker, ok := dataformat.Read(dataDir)
	if !ok || marker.Schema != dataformat.CurrentSchema {
		t.Fatalf("marker not written: %+v", marker)
	}
}

func TestEnsureDataFormatPassesWhenAlreadyCurrent(t *testing.T) {
	dataDir := t.TempDir()
	if err := dataformat.Write(dataDir, dataformat.Marker{
		Schema:    dataformat.CurrentSchema,
		WrittenBy: "test",
	}); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	if err := ensureDataFormat(dataDir); err != nil {
		t.Fatalf("current schema should pass: %v", err)
	}
}

func TestEnsureDataFormatMigratesLegacySessionsAutomatically(t *testing.T) {
	dataDir := t.TempDir()
	sessionsDir := filepath.Join(dataDir, "sessions")
	if err := os.MkdirAll(sessionsDir, 0o755); err != nil {
		t.Fatalf("create sessions dir: %v", err)
	}
	legacy := `{"session_id":"auto-migrate","title":"自动迁移","messages":[{"role":"user","content":"hi","created_at":"2026-12-01T00:00:00Z"}]}`
	if err := os.WriteFile(filepath.Join(sessionsDir, "auto-migrate.json"), []byte(legacy), 0o644); err != nil {
		t.Fatalf("write legacy file: %v", err)
	}

	if err := ensureDataFormat(dataDir); err != nil {
		t.Fatalf("legacy data should migrate automatically: %v", err)
	}
	marker, ok := dataformat.Read(dataDir)
	if !ok || marker.Schema != dataformat.CurrentSchema {
		t.Fatalf("marker should be current schema: %+v", marker)
	}
	if _, err := os.Stat(filepath.Join(sessionsDir, "auto-migrate.json")); !os.IsNotExist(err) {
		t.Fatal("legacy file should be archived")
	}
}

func TestEnsureDataFormatMigratesOlderSchemaAutomatically(t *testing.T) {
	dataDir := t.TempDir()
	if err := dataformat.Write(dataDir, dataformat.Marker{
		Schema:    dataformat.LegacySchema,
		WrittenBy: "old-version",
	}); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	if err := ensureDataFormat(dataDir); err != nil {
		t.Fatalf("schema 1 should migrate automatically: %v", err)
	}
	marker, ok := dataformat.Read(dataDir)
	if !ok || marker.Schema != dataformat.CurrentSchema {
		t.Fatalf("marker should be upgraded to current schema: %+v", marker)
	}
}
