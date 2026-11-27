package deepseek

import (
	"os"
	"testing"
)

func TestReadRealData(t *testing.T) {
	dataDir := os.Getenv("NOTE_AI_DATA_DIR_REAL")
	if dataDir == "" {
		t.Skip("NOTE_AI_DATA_DIR_REAL not set")
	}

	store := NewCredentialStore(dataDir)
	credentials, ok := store.Load()
	if !ok {
		t.Fatal("expected real credentials to load")
	}
	t.Logf("active key: %s", store.ActiveKey())
	t.Logf("label: %s", store.ActiveLabel())
	t.Logf("has bearer: %v, has cookie: %v", credentials.Bearer != "", credentials.Cookie != "")
	t.Logf("user agent: %s", credentials.UserAgent)

	accounts := store.ListAccounts()
	t.Logf("accounts: %d", len(accounts))
	for _, item := range accounts {
		t.Logf("  %+v", item)
	}

	links := NewLinkStore(dataDir)
	all := links.LoadAll()
	t.Logf("links: %d", len(all))
	if len(all) == 0 {
		t.Fatal("expected real session links")
	}
	for localID, link := range all {
		t.Logf("first link: %s -> %+v", localID, link)
		if link.ChatSessionID == "" {
			t.Fatalf("link %q has empty chat session id", localID)
		}
		break
	}
}
