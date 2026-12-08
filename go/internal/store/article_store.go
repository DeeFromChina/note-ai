package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"noteai/internal/dataformat"
	"noteai/internal/model"
)

const articleJSONSuffix = ".json"

type ArticleStore struct {
	baseDir string
	mu      sync.Mutex
}

func NewArticleStore(dataDir string) (*ArticleStore, error) {
	base := dataformat.ArticlesDir(dataDir)
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, err
	}
	return &ArticleStore{baseDir: base}, nil
}

func (a *ArticleStore) ownerDir(owner string) string {
	return filepath.Join(a.baseDir, ownerDirName(owner))
}

func (a *ArticleStore) articlePath(owner, articleID string) (string, error) {
	valid, err := ValidateSessionID(articleID)
	if err != nil {
		return "", err
	}
	return filepath.Join(a.ownerDir(owner), valid+articleJSONSuffix), nil
}

func (a *ArticleStore) Load(owner, articleID string) (*model.Article, error) {
	path, err := a.articlePath(owner, articleID)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var article model.Article
	if err := json.Unmarshal(raw, &article); err != nil {
		return nil, err
	}
	normalizeArticle(&article)
	return &article, nil
}

func (a *ArticleStore) Save(owner string, article model.Article) (*model.Article, error) {
	if _, err := ValidateSessionID(article.ID); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	normalizeArticle(&article)
	path, err := a.articlePath(owner, article.ID)
	if err != nil {
		return nil, err
	}
	if err := writeJSON(path, article); err != nil {
		return nil, err
	}
	return &article, nil
}

func (a *ArticleStore) Delete(owner, articleID string) error {
	path, err := a.articlePath(owner, articleID)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (a *ArticleStore) List(owner string) ([]model.Article, error) {
	dir := a.ownerDir(owner)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []model.Article{}, nil
		}
		return nil, err
	}
	list := make([]model.Article, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), articleJSONSuffix) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		var article model.Article
		if err := json.Unmarshal(raw, &article); err != nil {
			continue
		}
		normalizeArticle(&article)
		list = append(list, article)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].UpdatedAt != list[j].UpdatedAt {
			return list[i].UpdatedAt > list[j].UpdatedAt
		}
		return list[i].ID < list[j].ID
	})
	return list, nil
}

func normalizeArticle(article *model.Article) {
	if article.Segments == nil {
		article.Segments = []model.ArticleSegment{}
	}
	if article.SubChat == nil {
		article.SubChat = []model.ArticleSubMessage{}
	}
	if article.Status == "" {
		article.Status = "draft"
	}
}
