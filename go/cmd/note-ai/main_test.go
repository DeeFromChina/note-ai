package main

import (
	"os"
	"path/filepath"
	"strings"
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

func TestEnsureDataFormatBlocksLegacySessions(t *testing.T) {
	dataDir := t.TempDir()
	sessionsDir := filepath.Join(dataDir, "sessions")
	if err := os.MkdirAll(sessionsDir, 0o755); err != nil {
		t.Fatalf("create sessions dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sessionsDir, "legacy.json"), []byte(`{"messages":[]}`), 0o644); err != nil {
		t.Fatalf("write legacy file: %v", err)
	}

	err := ensureDataFormat(dataDir)
	if err == nil {
		t.Fatal("legacy data should block startup")
	}
	message := err.Error()
	for _, want := range []string{dataformat.LegacyToolName, "sessions"} {
		if !strings.Contains(message, want) {
			t.Fatalf("error message missing %q: %s", want, message)
		}
	}
}

func TestEnsureDataFormatRejectsOlderSchemaWithoutLegacyFiles(t *testing.T) {
	dataDir := t.TempDir()
	if err := dataformat.Write(dataDir, dataformat.Marker{
		Schema:    dataformat.LegacySchema,
		WrittenBy: "old-version",
	}); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	if err := ensureDataFormat(dataDir); err == nil {
		t.Fatal("older schema should block startup")
	}
}
