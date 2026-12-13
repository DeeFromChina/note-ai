package web

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"text/template"
)

//go:embed all:assets
var assetsFS embed.FS

//go:embed index.html partials/*.html
var pageFS embed.FS

const pageEntry = "index.html"

// devRoot 非空时前端资源改从磁盘读取，供本地调试使用：
// 改完 HTML/CSS/JS 刷新浏览器即可生效，无需重新编译。
var devRoot string

// SetDevRoot 开启前端调试模式，root 为包含 index.html 与 assets/ 的目录。
func SetDevRoot(root string) {
	devRoot = root
}

func serveEmbedded(w http.ResponseWriter, r *http.Request, name string) {
	requestPath := strings.TrimPrefix(r.URL.Path, "/")
	if requestPath == "" {
		requestPath = name
	}
	if requestPath == pageEntry {
		page, err := renderPage()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(page)
		return
	}
	if strings.HasPrefix(requestPath, "assets/") {
		clean := path.Clean(requestPath)
		if data, ok := readDevFile(clean); ok {
			writeAsset(w, clean, data)
			return
		}
		data, err := fs.ReadFile(assetsFS, clean)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		writeAsset(w, clean, data)
		return
	}
	http.NotFound(w, r)
}

// readDevFile 在调试模式下读取磁盘文件；未开启调试或文件不存在时返回 false，
// 由调用方回落到内嵌资源，保证调试模式不会因为缺文件而 404。
func readDevFile(name string) ([]byte, bool) {
	if devRoot == "" {
		return nil, false
	}
	data, err := os.ReadFile(filepath.Join(devRoot, filepath.FromSlash(name)))
	if err != nil {
		return nil, false
	}
	return data, true
}

// renderPage 拼装骨架与区域片段。调试模式下每次请求都重新读盘，
// 改片段刷新浏览器即生效；否则用编译期内嵌的同一份文件。
func renderPage() ([]byte, error) {
	sources, err := pageSources()
	if err != nil {
		return nil, err
	}
	tpl, err := template.New(pageEntry).ParseFS(sources, pageEntry, "partials/*.html")
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := tpl.ExecuteTemplate(&buf, pageEntry, nil); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func pageSources() (fs.FS, error) {
	if devRoot != "" {
		if _, err := os.Stat(filepath.Join(devRoot, pageEntry)); err == nil {
			return os.DirFS(devRoot), nil
		}
	}
	return pageFS, nil
}

func writeAsset(w http.ResponseWriter, name string, data []byte) {
	w.Header().Set("Content-Type", contentTypeFor(name))
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func contentTypeFor(name string) string {
	switch {
	case strings.HasSuffix(name, ".js"):
		return "text/javascript; charset=utf-8"
	case strings.HasSuffix(name, ".css"):
		return "text/css; charset=utf-8"
	case strings.HasSuffix(name, ".html"):
		return "text/html; charset=utf-8"
	case strings.HasSuffix(name, ".svg"):
		return "image/svg+xml"
	case strings.HasSuffix(name, ".json"):
		return "application/json; charset=utf-8"
	}
	return "application/octet-stream"
}