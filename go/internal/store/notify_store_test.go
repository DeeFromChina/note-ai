package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNotifyStoreEmptyWhenMissing(t *testing.T) {
	store, err := NewNotifyStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if store.NotifiedBoot() != "" {
		t.Fatalf("expected empty boot, got %q", store.NotifiedBoot())
	}
}

func TestNotifyStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store, err := NewNotifyStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MarkNotified("boot-a"); err != nil {
		t.Fatal(err)
	}
	if store.NotifiedBoot() != "boot-a" {
		t.Fatalf("got %q", store.NotifiedBoot())
	}

	reopened, err := NewNotifyStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.NotifiedBoot() != "boot-a" {
		t.Fatalf("expected persisted boot, got %q", reopened.NotifiedBoot())
	}
}

func TestNotifyStoreSurvivesCorruptFile(t *testing.T) {
	dir := t.TempDir()
	store, err := NewNotifyStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if store.NotifiedBoot() != "" {
		t.Fatalf("corrupt file should read as empty, got %q", store.NotifiedBoot())
	}
	if err := store.MarkNotified("boot-b"); err != nil {
		t.Fatal(err)
	}
	if store.NotifiedBoot() != "boot-b" {
		t.Fatalf("got %q", store.NotifiedBoot())
	}
	if filepath.Base(store.path) != "notify.json" {
		t.Fatalf("unexpected path %q", store.path)
	}
}
