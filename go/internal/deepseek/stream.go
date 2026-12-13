package deepseek

import (
	"bufio"
	"encoding/json"
	"io"
	"strconv"
	"strings"
)

const (
	KindThinking  = "thinking"
	KindSearch    = "search"
	KindAuxiliary = "auxiliary"
	KindResponse  = "response"
)

type StreamDelta struct {
	Kind string
	Text string
}

type StreamMetadata struct {
	RequestMessageID      *int64
	MessageID             *int64
	ChatSessionID         string
	Title                 string
	Close                 map[string]any
	Hint                  map[string]any
	AccumulatedTokenUsage int64
	AutoContinue          bool
	IncompleteMessage     bool
	HasPendingFragment    bool
}

type pathState struct {
	path string
	op   string
}

func ParseCompletionStream(reader io.Reader, meta *StreamMetadata, emit func(StreamDelta)) error {
	if meta == nil {
		meta = &StreamMetadata{}
	}
	meta.AccumulatedTokenUsage = -1

	state := &pathState{path: "message", op: "SET"}
	fragmentTypes := map[string]string{}

	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	scanner.Split(splitSSEBlocks)

	for scanner.Scan() {
		block := scanner.Text()
		event, ok := parseSSEBlock(block)
		if !ok {
			continue
		}
		dispatchEvent(event, meta, fragmentTypes, state, emit)
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return nil
}

func splitSSEBlocks(data []byte, atEOF bool) (int, []byte, error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	if index := strings.Index(string(data), "\n\n"); index >= 0 {
		return index + 2, data[:index], nil
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}

func parseSSEBlock(block string) ([]string, bool) {
	normalized := strings.ReplaceAll(block, "\r\n", "\n")
	if strings.TrimSpace(normalized) == "" {
		return nil, false
	}
	eventName := "message"
	dataLines := make([]string, 0, 4)
	for _, line := range strings.Split(normalized, "\n") {
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			eventName = strings.TrimSpace(line[len("event:"):])
			continue
		}
		if strings.HasPrefix(line, "data:") {
			value := line[len("data:"):]
			if strings.HasPrefix(value, " ") {
				value = value[1:]
			}
			dataLines = append(dataLines, value)
		}
	}
	dataText := strings.Join(dataLines, "\n")
	if dataText == "" {
		return []string{eventName, ""}, true
	}
	return []string{eventName, dataText}, true
}

func dispatchEvent(event []string, meta *StreamMetadata, fragmentTypes map[string]string, state *pathState, emit func(StreamDelta)) {
	eventName := event[0]
	dataText := event[1]
	if dataText == "" {
		return
	}

	var decoded any
	if err := json.Unmarshal([]byte(dataText), &decoded); err != nil {
		decoded = dataText
	}

	switch eventName {
	case "session_id":
		sessionID := asText(decoded)
		if sessionID == "" {
			if data, ok := decoded.(map[string]any); ok {
				sessionID = asText(data["id"])
			}
		}
		if sessionID != "" {
			meta.ChatSessionID = sessionID
		}
		return
	case "ready":
		data, ok := decoded.(map[string]any)
		if !ok {
			return
		}
		if sessionID := asText(firstNonNil(data["chat_session_id"], data["session_id"])); sessionID != "" {
			meta.ChatSessionID = sessionID
		}
		if requestID, ok := asInt(data["request_message_id"]); ok {
			meta.RequestMessageID = &requestID
		}
		return
	case "update_session":
		data, ok := decoded.(map[string]any)
		if !ok {
			return
		}
		if sessionID := asText(firstNonNil(data["chat_session_id"], data["session_id"])); sessionID != "" {
			meta.ChatSessionID = sessionID
		}
		return
	case "title":
		data, ok := decoded.(map[string]any)
		if !ok {
			return
		}
		if content := asText(data["content"]); content != "" {
			meta.Title = content
		}
		return
	case "close":
		if data, ok := decoded.(map[string]any); ok {
			meta.Close = data
		}
		return
	case "hint":
		if data, ok := decoded.(map[string]any); ok {
			meta.Hint = data
		}
		return
	case "message":
	default:
		return
	}

	data, ok := decoded.(map[string]any)
	if !ok {
		return
	}
	if path := asText(data["p"]); path != "" {
		if strings.HasPrefix(path, "message") {
			state.path = path
		} else {
			state.path = "message/" + path
		}
	}
	if op := asText(data["o"]); op != "" {
		state.op = op
	}
	collectResponseMetadata(state.path, data["v"], meta)
	applyMessageEvent(state.path, state.op, data["v"], fragmentTypes, emit)
}

func firstNonNil(values ...any) any {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}

func collectResponseMetadata(path string, value any, meta *StreamMetadata) {
	record, ok := value.(map[string]any)
	if !ok {
		return
	}
	if _, present := record["message_id"]; present {
		if parsed, ok := asInt(record["message_id"]); ok {
			meta.MessageID = &parsed
		} else {
			meta.MessageID = nil
		}
	}
	if _, present := record["request_message_id"]; present {
		if parsed, ok := asInt(record["request_message_id"]); ok {
			meta.RequestMessageID = &parsed
		}
	}
	if _, present := record["chat_session_id"]; present {
		if sessionID := asText(record["chat_session_id"]); sessionID != "" {
			meta.ChatSessionID = sessionID
		}
	}
	if _, present := record["accumulated_token_usage"]; present {
		if parsed, ok := asInt(record["accumulated_token_usage"]); ok {
			meta.AccumulatedTokenUsage = parsed
		}
	}
	if _, present := record["auto_continue"]; present {
		meta.AutoContinue = asBool(record["auto_continue"])
	}
	if _, present := record["has_pending_fragment"]; present {
		meta.HasPendingFragment = asBool(record["has_pending_fragment"])
	}
	if _, present := record["incomplete_message"]; present {
		meta.IncompleteMessage = record["incomplete_message"] != nil
	}
	if response, ok := record["response"].(map[string]any); ok {
		collectResponseMetadata(path+"/response", response, meta)
	}
}

func applyMessageEvent(path, op string, value any, fragmentTypes map[string]string, emit func(StreamDelta)) {
	tokens := splitPathTokens(path)
	last := ""
	if len(tokens) > 0 {
		last = tokens[len(tokens)-1]
	}

	if op == "BATCH" {
		patches, ok := value.([]any)
		if !ok {
			return
		}
		for _, patch := range patches {
			patchMap, ok := patch.(map[string]any)
			if !ok {
				continue
			}
			childPath := path
			if child := asText(patchMap["p"]); child != "" {
				childPath = path + "/" + child
			}
			childOp := asText(patchMap["o"])
			if childOp == "" {
				childOp = "SET"
			}
			applyMessageEvent(childPath, childOp, patchMap["v"], fragmentTypes, emit)
		}
		return
	}

	if record, ok := value.(map[string]any); ok {
		if response, ok := record["response"].(map[string]any); ok {
			emitFragments(path+"/response/fragments", response["fragments"], fragmentTypes, emit)
			return
		}
		if last == "response" {
			emitFragments(path+"/fragments", record["fragments"], fragmentTypes, emit)
			return
		}
	}

	if last == "fragments" {
		emitFragments(path, value, fragmentTypes, emit)
		return
	}

	if last == "content" {
		text, ok := value.(string)
		if !ok {
			return
		}
		fragmentPath := strings.Join(tokens[:len(tokens)-1], "/")
		fragmentType := resolveFragmentType(fragmentPath, fragmentTypes)
		if fragmentType != "" && text != "" {
			emit(StreamDelta{Kind: normalizeKind(fragmentType), Text: text})
		}
	}
}

func emitFragments(path string, fragments any, fragmentTypes map[string]string, emit func(StreamDelta)) {
	list, ok := fragments.([]any)
	if !ok {
		return
	}
	for index, fragment := range list {
		fragmentMap, ok := fragment.(map[string]any)
		if !ok {
			continue
		}
		fragmentPath := path + "/" + strconv.Itoa(index)
		fragmentType := asText(fragmentMap["type"])
		if fragmentType != "" {
			fragmentTypes[fragmentPath] = fragmentType
		}
		if content, ok := fragmentMap["content"].(string); ok && content != "" {
			emit(StreamDelta{Kind: normalizeKind(fragmentType), Text: content})
		}
	}
}

func resolveFragmentType(fragmentPath string, fragmentTypes map[string]string) string {
	if exact, ok := fragmentTypes[fragmentPath]; ok && exact != "" {
		return exact
	}
	index := strings.LastIndex(fragmentPath, "/")
	if index < 0 {
		return ""
	}
	prefix := fragmentPath[:index]
	last := fragmentPath[index+1:]
	parsed, err := strconv.Atoi(last)
	if err != nil || parsed >= 0 {
		return ""
	}

	bestIndex := 0
	bestType := ""
	hasBest := false
	for key, value := range fragmentTypes {
		if !strings.HasPrefix(key, prefix+"/") {
			continue
		}
		indexToken := strings.SplitN(key[len(prefix)+1:], "/", 2)[0]
		candidate, err := strconv.Atoi(indexToken)
		if err != nil {
			continue
		}
		if !hasBest || candidate > bestIndex {
			bestIndex = candidate
			bestType = value
			hasBest = true
		}
	}
	return bestType
}

func normalizeKind(fragmentType string) string {
	switch strings.ToUpper(strings.TrimSpace(fragmentType)) {
	case "THINK", "THINKING", "REASONING":
		return KindThinking
	case "SEARCH", "SEARCH_RESULT", "WEB_SEARCH":
		return KindSearch
	case "RESPONSE":
		return KindResponse
	case "":
		return KindResponse
	default:
		return KindAuxiliary
	}
}

func splitPathTokens(path string) []string {
	raw := strings.Split(path, "/")
	tokens := make([]string, 0, len(raw))
	for _, token := range raw {
		if token != "" {
			tokens = append(tokens, token)
		}
	}
	return tokens
}

func asBool(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return typed != "" && typed != "0" && strings.ToLower(typed) != "false"
	case float64:
		return typed != 0
	case json.Number:
		parsed, err := typed.Float64()
		return err == nil && parsed != 0
	case nil:
		return false
	default:
		return true
	}
}
