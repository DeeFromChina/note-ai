package deepseek

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func writeJSONAtomic(path string, payload any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(payload); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), "*.tmp")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err := temp.Write(buf.Bytes()); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tempName, 0o600); err != nil {
		return err
	}
	return os.Rename(tempName, path)
}

func formatISOUTC(t time.Time) string {
	utc := t.UTC()
	if utc.Nanosecond()/1000 == 0 {
		return utc.Format("2006-01-02T15:04:05-07:00")
	}
	return utc.Format("2006-01-02T15:04:05.000000-07:00")
}

func timeFromSeconds(seconds float64) time.Time {
	whole, frac := math.Modf(seconds)
	micros := math.RoundToEven(frac * 1e6)
	if micros < 0 {
		micros += 1e6
		whole -= 1
	} else if micros >= 1e6 {
		micros -= 1e6
		whole += 1
	}
	return time.Unix(int64(whole), int64(micros)*1000).UTC()
}

func timestampToISO(value any) string {
	seconds, ok := toFloat(value)
	if !ok {
		return nowISO()
	}
	return formatISOUTC(timeFromSeconds(seconds))
}

func optionalTimestampToISO(value any) *string {
	seconds, ok := toFloat(value)
	if !ok {
		return nil
	}
	text := formatISOUTC(timeFromSeconds(seconds))
	return &text
}

func nowISO() string {
	return formatISOUTC(time.Now())
}

func toFloat(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		if err != nil {
			return 0, false
		}
		return parsed, true
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return 0, false
		}
		parsed, err := strconv.ParseFloat(trimmed, 64)
		if err != nil {
			return 0, false
		}
		return parsed, true
	}
	return 0, false
}

func toInt64(value any) (int64, bool) {
	parsed, ok := toFloat(value)
	if !ok {
		return 0, false
	}
	return int64(parsed), true
}

func asText(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case json.Number:
		return typed.String()
	case float64:
		return numberText(typed)
	case float32:
		return numberText(float64(typed))
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	}
	return ""
}

func asInt(value any) (int64, bool) {
	switch typed := value.(type) {
	case bool:
		return 0, false
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case float64:
		if typed == float64(int64(typed)) {
			return int64(typed), true
		}
		return 0, false
	case json.Number:
		if parsed, err := typed.Int64(); err == nil {
			return parsed, true
		}
		return 0, false
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return 0, false
		}
		parsed, err := strconv.ParseInt(trimmed, 10, 64)
		if err != nil {
			return 0, false
		}
		return parsed, true
	}
	return 0, false
}

func numberText(value float64) string {
	if value == float64(int64(value)) {
		return strconv.FormatInt(int64(value), 10)
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func asIntOrZero(value any) int {
	parsed, ok := asInt(value)
	if !ok {
		return 0
	}
	return int(parsed)
}

func truncateChars(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	count := 0
	for index := range value {
		if count == limit {
			return value[:index]
		}
		count++
	}
	return value
}

func expireAtText(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		if typed {
			return "True"
		}
		return "False"
	case json.Number:
		if parsed, err := typed.Int64(); err == nil {
			return strconv.FormatInt(parsed, 10)
		}
		if parsed, err := typed.Float64(); err == nil {
			return numberText(parsed)
		}
		return typed.String()
	case float64:
		return numberText(typed)
	case float32:
		return numberText(float64(typed))
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	}
	return ""
}
