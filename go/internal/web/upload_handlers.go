package web

import (
	"fmt"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"

	"noteai/internal/chat"
)

const (
	maxUploadFiles     = 20
	maxUploadFileBytes = 100 << 20 // 100MB
)

type uploadedFile struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	IsImage    bool   `json:"is_image"`
	SignedPath string `json:"signed_path"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
}

// handleFileUpload 接收浏览器上传的文件，逐个上传到 DeepSeek 网页端存储并返回 file_id。
// 协议对齐网页端：文件由 DeepSeek 侧持有，本地不落盘，仅回传元数据供消息展示与补全透传。
// GET 请求复用为批量刷新签名访问路径（handleFilesFetch）。
func (s *Server) handleFileUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		s.handleFilesFetch(w, r)
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if s.currentUser(r) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "请先登录"})
		return
	}
	client := s.deepseekClient()
	if client == nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": chat.ErrNoDeepSeekCredentials.Error()})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxUploadFiles*maxUploadFileBytes+(1<<20))
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid upload: " + err.Error()})
		return
	}
	headers := multipartFiles(r, "file")
	if len(headers) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "form field file is required"})
		return
	}
	if len(headers) > maxUploadFiles {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("最多上传 %d 个文件", maxUploadFiles)})
		return
	}

	thinking := asBool(r.FormValue("thinking"))

	files := make([]uploadedFile, 0, len(headers))
	for _, header := range headers {
		if header.Size > maxUploadFileBytes {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("文件 %s 超过 100MB", header.Filename)})
			return
		}
		file, err := header.Open()
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		name := uploadFilename(header.Filename)
		info, uploadErr := client.UploadFile(file, name, header.Size, thinking)
		file.Close()
		if uploadErr != nil {
			s.writeChatError(w, uploadErr)
			return
		}
		files = append(files, uploadedFile{
			ID:         info.ID,
			Name:       name,
			Size:       header.Size,
			IsImage:    info.IsImage,
			SignedPath: info.SignedPath,
			Width:      info.Width,
			Height:     info.Height,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

func multipartFiles(r *http.Request, field string) []*multipart.FileHeader {
	if r.MultipartForm == nil || r.MultipartForm.File == nil {
		return nil
	}
	return r.MultipartForm.File[field]
}

func uploadFilename(name string) string {
	name = filepath.Base(name)
	if name == "" || name == "." || name == string(filepath.Separator) {
		return "upload"
	}
	return name
}

// handleFilesFetch 批量刷新文件的签名访问路径，供历史消息渲染附件（图片缩略图 / 下载）时实时取用。
func (s *Server) handleFilesFetch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if s.currentUser(r) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "请先登录"})
		return
	}
	client := s.deepseekClient()
	if client == nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": chat.ErrNoDeepSeekCredentials.Error()})
		return
	}

	raw := r.URL.Query().Get("file_ids")
	if raw == "" {
		writeJSON(w, http.StatusOK, map[string]any{"files": []uploadedFile{}})
		return
	}
	var ids []string
	for _, part := range strings.Split(raw, ",") {
		if id := strings.TrimSpace(part); id != "" {
			ids = append(ids, id)
		}
	}

	infos, err := client.FetchFiles(ids)
	if err != nil {
		s.writeChatError(w, err)
		return
	}
	files := make([]uploadedFile, 0, len(infos))
	for _, info := range infos {
		files = append(files, uploadedFile{
			ID:         info.ID,
			Name:       info.Name,
			Size:       info.Size,
			IsImage:    info.IsImage,
			SignedPath: info.SignedPath,
			Width:      info.Width,
			Height:     info.Height,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}