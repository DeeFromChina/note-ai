package store

import (
	"strings"
	"time"
)

var zonedLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.000000-07:00",
	"2006-01-02T15:04:05.000-07:00",
	"2006-01-02T15:04:05-07:00",
}

var naiveLayouts = []string{
	"2006-01-02T15:04:05.000000",
	"2006-01-02T15:04:05.000",
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

func ParseTimestamp(value string) (time.Time, bool) {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return time.Time{}, false
	}
	normalized := strings.Replace(raw, "Z", "+00:00", 1)
	for _, layout := range zonedLayouts {
		if parsed, err := time.Parse(layout, normalized); err == nil {
			return parsed, true
		}
	}
	for _, layout := range naiveLayouts {
		if parsed, err := time.ParseInLocation(layout, normalized, time.Local); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func SortKey(value string) time.Time {
	if parsed, ok := ParseTimestamp(value); ok {
		return parsed
	}
	return time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)
}

func LatestLocalActivity(recordTime, messageTime string) string {
	candidates := make([]string, 0, 2)
	for _, value := range []string{recordTime, messageTime} {
		if strings.TrimSpace(value) != "" {
			candidates = append(candidates, value)
		}
	}
	if len(candidates) == 0 {
		return ""
	}

	type dated struct {
		value string
		stamp time.Time
	}
	datedList := make([]dated, 0, len(candidates))
	for _, value := range candidates {
		if stamp, ok := ParseTimestamp(value); ok {
			datedList = append(datedList, dated{value: value, stamp: stamp})
		}
	}
	if len(datedList) == 0 {
		return candidates[0]
	}

	best := datedList[0]
	for _, item := range datedList[1:] {
		if item.stamp.After(best.stamp) {
			best = item
		}
	}
	return best.value
}
