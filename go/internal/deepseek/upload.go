package deepseek

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	filePollInterval = time.Second
	filePollAttempts = 60
)

// UploadFile 上传单个文件到 DeepSeek 网页端存储，返回文件元数据（含签名访问路径与图片标记）。
// 协议对齐网页端：multipart 字段 file、PoW 挑战、上传后轮询状态直到 SUCCESS / FAILED。
func (c *Client) UploadFile(file io.Reader, filename string, size int64, thinkingEnabled bool) (*UploadedFile, error) {
	header, err := c.powHeader(uploadFilePath)
	if err != nil {
		return nil, err
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(part, file); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}

	req, err := http.NewRequest(http.MethodPost, DeepSeekOrigin+uploadFilePath, &body)
	if err != nil {
		return nil, err
	}
	for key, value := range buildBrowserHeaders(c.credentials) {
		req.Header.Set(key, value)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("x-ds-pow-response", header)
	req.Header.Set("x-file-size", strconv.FormatInt(size, 10))
	req.Header.Set("x-model-type", "default")
	req.Header.Set("x-thinking-enabled", boolText(thinkingEnabled))

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, &WebError{Message: fmt.Sprintf("DeepSeek %s network error: %v", uploadFilePath, err)}
	}
	defer resp.Body.Close()

	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, &WebError{Message: fmt.Sprintf("DeepSeek %s read error: %v", uploadFilePath, err)}
	}
	if resp.StatusCode >= 400 {
		return nil, &WebError{
			Message: fmt.Sprintf("DeepSeek %s failed with %d: %s", uploadFilePath, resp.StatusCode, truncateChars(string(payload), 300)),
			Status:  resp.StatusCode,
		}
	}
	if bizErr := bizErrorFromPayload(payload); bizErr != nil {
		return nil, bizErr
	}

	decoded, err := decodePayload(payload)
	if err != nil {
		return nil, err
	}
	fileID := asText(extractBizData(decoded)["id"])
	if fileID == "" {
		return nil, &WebError{Message: fmt.Sprintf("DeepSeek upload did not return a file id: %s", truncateChars(string(payload), 300))}
	}

	fileInfo, err := c.waitFileReady(fileID)
	if err != nil {
		return nil, err
	}
	if fileInfo.ID == "" {
		fileInfo.ID = fileID
	}
	return fileInfo, nil
}

// waitFileReady 轮询文件解析状态，直到成功或失败；成功时返回文件元数据（含签名访问路径）。
func (c *Client) waitFileReady(fileID string) (*UploadedFile, error) {
	query := fetchFilesPath + "?file_ids=" + url.QueryEscape(fileID)
	var lastStatus string
	for attempt := 0; attempt < filePollAttempts; attempt++ {
		payload, _, err := c.request(http.MethodGet, query, nil, nil)
		if err != nil {
			return nil, err
		}
		decoded, err := decodePayload(payload)
		if err != nil {
			return nil, err
		}
		files, _ := extractBizData(decoded)["files"].([]any)
		for _, item := range files {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if id := asText(entry["id"]); id != fileID {
				continue
			}
			status := strings.ToUpper(asText(entry["status"]))
			lastStatus = status
			switch status {
			case "SUCCESS", "PROCESSED", "READY":
				info := uploadedFileFromEntry(entry)
				return &info, nil
			case "FAILED":
				message := asText(entry["error_message"])
				if message == "" {
					message = asText(entry["error_code"])
				}
				if message == "" {
					message = "unknown error"
				}
				return nil, &WebError{Message: fmt.Sprintf("DeepSeek 文件处理失败: %s", message)}
			}
		}
		time.Sleep(filePollInterval)
	}
	return nil, &WebError{Message: fmt.Sprintf("DeepSeek 文件处理超时（最后状态：%s）", lastStatus)}
}

func boolText(value bool) string {
	if value {
		return "1"
	}
	return "0"
}

// UploadedFile 是 DeepSeek 网页端存储的文件元数据。SignedPath 为签名访问相对路径
// （形如 /file?file_id=…&state=…），访问时需拼上 DeepSeekOrigin。
type UploadedFile struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	IsImage    bool   `json:"is_image"`
	SignedPath string `json:"signed_path"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
}

// FetchFiles 批量获取文件最新信息（含签名访问路径），供历史消息渲染时刷新签名使用。
func (c *Client) FetchFiles(fileIDs []string) ([]UploadedFile, error) {
	if len(fileIDs) == 0 {
		return nil, nil
	}
	query := fetchFilesPath + "?file_ids=" + url.QueryEscape(strings.Join(fileIDs, ","))
	payload, _, err := c.request(http.MethodGet, query, nil, nil)
	if err != nil {
		return nil, err
	}
	return parseUploadedFiles(payload)
}

func parseUploadedFiles(payload []byte) ([]UploadedFile, error) {
	decoded, err := decodePayload(payload)
	if err != nil {
		return nil, err
	}
	items, _ := extractBizData(decoded)["files"].([]any)
	result := make([]UploadedFile, 0, len(items))
	for _, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		result = append(result, uploadedFileFromEntry(entry))
	}
	return result, nil
}

func uploadedFileFromEntry(entry map[string]any) UploadedFile {
	size, _ := asInt(entry["file_size"])
	width, _ := asInt(entry["width"])
	height, _ := asInt(entry["height"])
	return UploadedFile{
		ID:         asText(entry["id"]),
		Name:       asText(entry["file_name"]),
		Size:       size,
		IsImage:    asBool(entry["is_image"]),
		SignedPath: asText(entry["signed_path"]),
		Width:      int(width),
		Height:     int(height),
	}
}