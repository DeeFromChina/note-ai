package store

import (
	"testing"
	"time"
)

func TestParseTimestampVariants(t *testing.T) {
	withZone := "2026-11-26T11:41:12.338946+00:00"
	if ts, ok := ParseTimestamp(withZone); !ok || ts.IsZero() {
		t.Fatalf("failed to parse zoned timestamp %q", withZone)
	}

	zulu := "2026-11-26T11:41:12Z"
	if ts, ok := ParseTimestamp(zulu); !ok {
		t.Fatalf("failed to parse Z suffix %q", zulu)
	} else if ts.UTC().Hour() != 11 {
		t.Errorf("Z suffix parsed wrong hour: %d", ts.UTC().Hour())
	}

	naive := "2026-11-26T11:41:12"
	if ts, ok := ParseTimestamp(naive); !ok {
		t.Fatalf("failed to parse naive timestamp %q", naive)
	} else if ts.Hour() != 11 {
		t.Errorf("naive timestamp should stay in local wall clock, got hour %d", ts.Hour())
	}

	if _, ok := ParseTimestamp(""); ok {
		t.Error("empty string should not parse")
	}
	if _, ok := ParseTimestamp("bad"); ok {
		t.Error("invalid string should not parse")
	}
}

func TestLatestLocalActivityPrefersNewer(t *testing.T) {
	recordTime := "2026-10-12T05:46:07"
	messageTime := "2026-11-26T11:41:12.338946+00:00"
	if got := LatestLocalActivity(recordTime, messageTime); got != messageTime {
		t.Errorf("expected newer message time, got %q", got)
	}

	if got := LatestLocalActivity(messageTime, recordTime); got != messageTime {
		t.Errorf("order should not matter, got %q", got)
	}

	if got := LatestLocalActivity("", ""); got != "" {
		t.Errorf("expected empty result, got %q", got)
	}

	if got := LatestLocalActivity("bad", ""); got != "bad" {
		t.Errorf("unparseable single value should pass through, got %q", got)
	}
}

func TestSortKeyHandlesMixedFormats(t *testing.T) {
	older := SortKey("2026-10-12T05:46:07")
	newer := SortKey("2026-11-26T11:41:12.338946+00:00")
	if !newer.After(older) {
		t.Error("mixed timestamp formats must sort by real time, not string order")
	}

	empty := SortKey("")
	if !empty.Equal(time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Error("empty value should map to the zero sentinel")
	}
}

func TestResumedSessionSortsFirst(t *testing.T) {
	type summary struct {
		id        string
		updatedAt string
	}
	items := []summary{
		{id: "stale", updatedAt: "2026-10-12T05:46:07"},
		{id: "resumed", updatedAt: LatestLocalActivity("2026-10-12T05:46:07", "2026-11-26T11:41:12.338946+00:00")},
		{id: "older", updatedAt: "2026-11-20T09:00:00"},
	}

	best := 0
	for i := 1; i < len(items); i++ {
		if SortKey(items[i].updatedAt).After(SortKey(items[best].updatedAt)) {
			best = i
		}
	}
	if items[best].id != "resumed" {
		t.Errorf("expected resumed session to sort first, got %q", items[best].id)
	}
}
