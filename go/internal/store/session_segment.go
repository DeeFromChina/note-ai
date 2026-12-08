package store

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"noteai/internal/model"
)

func readMeta(dir string) (SessionMeta, error) {
	raw, err := os.ReadFile(filepath.Join(dir, metaFileName))
	if err != nil {
		return SessionMeta{}, err
	}
	var meta SessionMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return SessionMeta{}, err
	}
	return meta, nil
}

func writeMeta(dir string, meta SessionMeta) error {
	return writeJSON(filepath.Join(dir, metaFileName), meta)
}

func segmentFileName(firstSeq int64) string {
	return fmt.Sprintf("%s%0*d%s", segmentPrefix, segmentNameWidth, firstSeq, segmentSuffix)
}

func parseSegmentName(name string) (int64, bool) {
	if !strings.HasPrefix(name, segmentPrefix) || !strings.HasSuffix(name, segmentSuffix) {
		return 0, false
	}
	raw := strings.TrimSuffix(strings.TrimPrefix(name, segmentPrefix), segmentSuffix)
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, false
	}
	return value, true
}

func listSegments(dir string) ([]segmentInfo, error) {
	entries, err := os.ReadDir(filepath.Join(dir, segmentsDirName))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	segments := make([]segmentInfo, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		firstSeq, ok := parseSegmentName(entry.Name())
		if !ok {
			continue
		}
		segments = append(segments, segmentInfo{name: entry.Name(), firstSeq: firstSeq})
	}
	sort.Slice(segments, func(i, j int) bool {
		return segments[i].firstSeq < segments[j].firstSeq
	})
	return segments, nil
}

func readSegmentLines(path string) ([]segmentLine, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = file.Close()
	}()

	reader := bufio.NewReaderSize(file, 64*1024)
	lines := make([]segmentLine, 0, 256)
	for {
		raw, err := reader.ReadBytes('\n')
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) > 0 {
			var line segmentLine
			if jsonErr := json.Unmarshal(trimmed, &line); jsonErr == nil && line.Role != "" {
				lines = append(lines, line)
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return lines, err
		}
	}
	return lines, nil
}

func (s *SessionStore) IterateMessages(sessionID string, fn func(index int, message model.ChatMessage) error) (int, error) {
	valid, err := ValidateSessionID(sessionID)
	if err != nil {
		return 0, err
	}
	dir, ok := s.resolveDir(valid)
	if !ok {
		return 0, ErrSessionNotFound
	}
	segments, err := listSegments(dir)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, segment := range segments {
		err := scanSegmentLines(filepath.Join(dir, segmentsDirName, segment.name), func(line segmentLine) error {
			count++
			return fn(count-1, line.toMessage())
		})
		if err != nil {
			return count, err
		}
	}
	return count, nil
}

func scanSegmentLines(path string, fn func(line segmentLine) error) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() {
		_ = file.Close()
	}()

	reader := bufio.NewReaderSize(file, 64*1024)
	for {
		raw, err := reader.ReadBytes('\n')
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) > 0 {
			var line segmentLine
			if jsonErr := json.Unmarshal(trimmed, &line); jsonErr == nil && line.Role != "" {
				if fnErr := fn(line); fnErr != nil {
					return fnErr
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

var errStopScan = errors.New("stop scan")

func loadAllMessages(dir string) ([]model.ChatMessage, error) {
	segments, err := listSegments(dir)
	if err != nil {
		return nil, err
	}
	messages := make([]model.ChatMessage, 0, 64)
	for _, segment := range segments {
		lines, err := readSegmentLines(filepath.Join(dir, segmentsDirName, segment.name))
		if err != nil {
			return nil, err
		}
		for _, line := range lines {
			messages = append(messages, line.toMessage())
		}
	}
	return messages, nil
}

func previewText(value string, limit int) string {
	trimmed := strings.TrimSpace(value)
	if limit <= 0 {
		return ""
	}
	count := 0
	for index := range trimmed {
		if count == limit {
			return trimmed[:index]
		}
		count++
	}
	return trimmed
}

func writeJSON(path string, payload interface{}) error {
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = os.Remove(tmpName)
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	return nil
}
