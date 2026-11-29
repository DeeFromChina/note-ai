package store

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type NotifyStore struct {
	path string
}

type notifyRecord struct {
	NotifiedBoot string `json:"notified_boot"`
}

func NewNotifyStore(dataDir string) (*NotifyStore, error) {
	base := filepath.Join(dataDir, "update")
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, err
	}
	return &NotifyStore{path: filepath.Join(base, "notify.json")}, nil
}

func (n *NotifyStore) NotifiedBoot() string {
	raw, err := os.ReadFile(n.path)
	if err != nil {
		return ""
	}
	var record notifyRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return ""
	}
	return record.NotifiedBoot
}

func (n *NotifyStore) MarkNotified(bootID string) error {
	if bootID == "" {
		return nil
	}
	return writeJSON(n.path, notifyRecord{NotifiedBoot: bootID})
}
