package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/pbkdf2"

	"noteai/internal/model"
)

const (
	TokenCookieName   = "note_ai_session"
	TokenTTLHours     = 24 * 14
	PBKDF2Iterations  = 200000
	MinPasswordLength = 6
	MaxPasswordLength = 128
)

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_\-\x{4e00}-\x{9fa5}]{3,24}$`)

type AuthError struct {
	Message string
	Status  string
}

func (e *AuthError) Error() string {
	return e.Message
}

func NewAuthError(message, status string) *AuthError {
	return &AuthError{Message: message, Status: status}
}

func ValidateUsername(username string) (string, error) {
	cleaned := strings.TrimSpace(username)
	if !usernamePattern.MatchString(cleaned) {
		return "", NewAuthError("用户名需为 3-24 位中文、字母、数字、下划线或短横线", "400 Bad Request")
	}
	return cleaned, nil
}

func ValidatePassword(password string) (string, error) {
	if len(password) < MinPasswordLength {
		return "", NewAuthError(fmt.Sprintf("密码至少需要 %d 位", MinPasswordLength), "400 Bad Request")
	}
	if len(password) > MaxPasswordLength {
		return "", NewAuthError(fmt.Sprintf("密码不能超过 %d 位", MaxPasswordLength), "400 Bad Request")
	}
	return password, nil
}

func HashPassword(password string, salt []byte) string {
	if salt == nil {
		salt = make([]byte, 16)
		_, _ = rand.Read(salt)
	}
	digest := pbkdf2.Key([]byte(password), salt, PBKDF2Iterations, 32, sha256.New)
	return fmt.Sprintf("pbkdf2_sha256$%d$%s$%s", PBKDF2Iterations, hex.EncodeToString(salt), hex.EncodeToString(digest))
}

func VerifyPassword(password, stored string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2_sha256" {
		return false
	}
	salt, err := hex.DecodeString(parts[2])
	if err != nil {
		return false
	}
	expected, err := hex.DecodeString(parts[3])
	if err != nil {
		return false
	}
	var rounds int
	if _, err := fmt.Sscanf(parts[1], "%d", &rounds); err != nil {
		return false
	}
	candidate := pbkdf2.Key([]byte(password), salt, rounds, len(expected), sha256.New)
	return subtle.ConstantTimeCompare(candidate, expected) == 1
}

func ParseCookieHeader(raw string) map[string]string {
	cookies := map[string]string{}
	for _, chunk := range strings.Split(raw, ";") {
		if !strings.Contains(chunk, "=") {
			continue
		}
		parts := strings.SplitN(chunk, "=", 2)
		key := strings.TrimSpace(parts[0])
		if key != "" {
			cookies[key] = strings.TrimSpace(parts[1])
		}
	}
	return cookies
}

func BuildSetCookie(token string, maxAgeSeconds int) string {
	return fmt.Sprintf("%s=%s; Path=/; Max-Age=%d; HttpOnly; SameSite=Lax", TokenCookieName, token, maxAgeSeconds)
}

func BuildClearCookie() string {
	return fmt.Sprintf("%s=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax", TokenCookieName)
}

type userRecord struct {
	Username     string `json:"username"`
	PasswordHash string `json:"password_hash"`
	CreatedAt    string `json:"created_at"`
}

type tokenRecord struct {
	Username  string `json:"username"`
	CreatedAt string `json:"created_at"`
	ExpiresAt string `json:"expires_at"`
}

type Store struct {
	mu        sync.Mutex
	baseDir   string
	usersPath string
	tokens    string
}

func NewStore(dataDir string) (*Store, error) {
	base := filepath.Join(dataDir, "auth")
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, err
	}
	return &Store{
		baseDir:   base,
		usersPath: filepath.Join(base, "users.json"),
		tokens:    filepath.Join(base, "tokens.json"),
	}, nil
}

func (s *Store) Register(username, password string) (string, error) {
	cleaned, err := ValidateUsername(username)
	if err != nil {
		return "", err
	}
	if _, err := ValidatePassword(password); err != nil {
		return "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	users := s.loadUsers()
	if _, exists := users[cleaned]; exists {
		return "", NewAuthError("该用户名已被注册", "400 Bad Request")
	}
	users[cleaned] = userRecord{
		Username:     cleaned,
		PasswordHash: HashPassword(password, nil),
		CreatedAt:    model.UTCNowISO(),
	}
	if err := s.saveUsers(users); err != nil {
		return "", err
	}
	return cleaned, nil
}

func (s *Store) Authenticate(username, password string) (string, error) {
	cleaned := strings.TrimSpace(username)
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.loadUsers()[cleaned]
	if !ok || !VerifyPassword(password, record.PasswordHash) {
		return "", NewAuthError("用户名或密码不正确", "401 Unauthorized")
	}
	return cleaned, nil
}

func (s *Store) UserExists(username string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.loadUsers()[strings.TrimSpace(username)]
	return ok
}

func (s *Store) CreateToken(username string) (string, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tokens := s.loadTokens()
	s.pruneTokens(tokens)

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	expiresAt := time.Now().UTC().Add(TokenTTLHours * time.Hour)
	tokens[token] = tokenRecord{
		Username:  username,
		CreatedAt: model.UTCNowISO(),
		ExpiresAt: expiresAt.Format(time.RFC3339Nano),
	}
	if err := s.saveTokens(tokens); err != nil {
		return "", time.Time{}, err
	}
	return token, expiresAt, nil
}

func (s *Store) ResolveToken(token string) (string, bool) {
	if token == "" {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	tokens := s.loadTokens()
	record, ok := tokens[token]
	if !ok {
		return "", false
	}
	expiresAt, err := time.Parse(time.RFC3339Nano, record.ExpiresAt)
	if err != nil {
		delete(tokens, token)
		_ = s.saveTokens(tokens)
		return "", false
	}
	if !expiresAt.After(time.Now().UTC()) {
		delete(tokens, token)
		_ = s.saveTokens(tokens)
		return "", false
	}
	username := strings.TrimSpace(record.Username)
	return username, username != ""
}

func (s *Store) RevokeToken(token string) error {
	if token == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	tokens := s.loadTokens()
	if _, ok := tokens[token]; !ok {
		return nil
	}
	delete(tokens, token)
	return s.saveTokens(tokens)
}

func (s *Store) pruneTokens(tokens map[string]tokenRecord) {
	now := time.Now().UTC()
	for key, record := range tokens {
		expiresAt, err := time.Parse(time.RFC3339Nano, record.ExpiresAt)
		if err != nil || !expiresAt.After(now) {
			delete(tokens, key)
		}
	}
}

func (s *Store) loadUsers() map[string]userRecord {
	var payload struct {
		Users map[string]userRecord `json:"users"`
	}
	s.readJSON(s.usersPath, &payload)
	if payload.Users == nil {
		return map[string]userRecord{}
	}
	return payload.Users
}

func (s *Store) saveUsers(users map[string]userRecord) error {
	return writeJSON(s.usersPath, map[string]interface{}{"users": users})
}

func (s *Store) loadTokens() map[string]tokenRecord {
	var payload struct {
		Tokens map[string]tokenRecord `json:"tokens"`
	}
	s.readJSON(s.tokens, &payload)
	if payload.Tokens == nil {
		return map[string]tokenRecord{}
	}
	return payload.Tokens
}

func (s *Store) saveTokens(tokens map[string]tokenRecord) error {
	return writeJSON(s.tokens, map[string]interface{}{"tokens": tokens})
}

func (s *Store) readJSON(path string, target interface{}) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	_ = json.Unmarshal(raw, target)
}

func writeJSON(path string, payload interface{}) error {
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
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
	return os.Rename(tmpName, path)
}

var ErrInvalidCredentials = errors.New("invalid credentials")
var _ = hmac.Equal
