package deepseek

import (
	"fmt"
	"io"
	"net/http"
	"time"
)

func httpGetRaw(rawURL string, timeout time.Duration) ([]byte, error) {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(rawURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("GET %s failed with %d", rawURL, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func httpGetJSON(rawURL string, timeout time.Duration) (map[string]any, error) {
	raw, err := httpGetRaw(rawURL, timeout)
	if err != nil {
		return nil, err
	}
	var decoded map[string]any
	if err := decodeJSONBytes(raw, &decoded); err != nil {
		return nil, err
	}
	return decoded, nil
}
