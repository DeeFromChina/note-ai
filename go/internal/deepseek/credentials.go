package deepseek

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type Credentials struct {
	Cookie    string `json:"cookie"`
	Bearer    string `json:"bearer"`
	UserAgent string `json:"user_agent"`
}

const DefaultUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 " +
	"(KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"

func (c Credentials) IsConfigured() bool {
	return strings.TrimSpace(c.Cookie) != "" || strings.TrimSpace(c.Bearer) != ""
}

func (c Credentials) UserAgentOrDefault() string {
	if strings.TrimSpace(c.UserAgent) == "" {
		return DefaultUserAgent
	}
	return c.UserAgent
}

type accountEntry struct {
	Cookie    string `json:"cookie"`
	Bearer    string `json:"bearer"`
	UserAgent string `json:"user_agent"`
	Label     string `json:"label"`
	UpdatedAt string `json:"updated_at"`
	Identity  string `json:"identity"`
}

type AccountSummary struct {
	Account   string `json:"account"`
	Label     string `json:"label"`
	UpdatedAt string `json:"updated_at"`
	HasBearer bool   `json:"has_bearer"`
	HasCookie bool   `json:"has_cookie"`
	Active    bool   `json:"active"`
}

type credentialFile struct {
	Active   string                  `json:"active"`
	Accounts map[string]accountEntry `json:"accounts"`
}

type CredentialStore struct {
	path string
}

func NewCredentialStore(dataDir string) *CredentialStore {
	return &CredentialStore{path: filepath.Join(dataDir, "deepseek", "credentials.json")}
}

func (s *CredentialStore) fingerprint(credentials Credentials) string {
	seed := strings.TrimSpace(credentials.Bearer) + "\n" + strings.TrimSpace(credentials.Cookie)
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:])[:16]
}

func entryFrom(credentials Credentials, label, updatedAt, identity string) accountEntry {
	if updatedAt == "" {
		updatedAt = nowISO()
	}
	return accountEntry{
		Cookie:    credentials.Cookie,
		Bearer:    credentials.Bearer,
		UserAgent: credentials.UserAgent,
		Label:     label,
		UpdatedAt: updatedAt,
		Identity:  identity,
	}
}

func credentialsFrom(entry accountEntry) Credentials {
	return Credentials{
		Cookie:    entry.Cookie,
		Bearer:    entry.Bearer,
		UserAgent: entry.UserAgent,
	}
}

func (s *CredentialStore) read() credentialFile {
	empty := credentialFile{Active: "", Accounts: map[string]accountEntry{}}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return empty
	}
	var generic map[string]json.RawMessage
	if err := json.Unmarshal(raw, &generic); err != nil {
		return empty
	}
	if generic == nil {
		return empty
	}

	if accountsRaw, ok := generic["accounts"]; ok {
		var accounts map[string]accountEntry
		if err := json.Unmarshal(accountsRaw, &accounts); err == nil && accounts != nil {
			active := ""
			if activeRaw, ok := generic["active"]; ok {
				var activeValue string
				if err := json.Unmarshal(activeRaw, &activeValue); err == nil {
					active = activeValue
				}
			}
			if _, exists := accounts[active]; !exists {
				active = firstInsertionKey(accountsRaw, accounts)
			}
			return credentialFile{Active: active, Accounts: accounts}
		}
	}

	var legacy accountEntry
	if err := json.Unmarshal(raw, &legacy); err != nil {
		return empty
	}
	credentials := credentialsFrom(legacy)
	if !credentials.IsConfigured() {
		return empty
	}
	key := s.fingerprint(credentials)
	return credentialFile{
		Active:   key,
		Accounts: map[string]accountEntry{key: entryFrom(credentials, "", legacy.UpdatedAt, "")},
	}
}

func firstInsertionKey(raw json.RawMessage, accounts map[string]accountEntry) string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return ""
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return ""
	}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return ""
		}
		key, ok := keyTok.(string)
		if !ok {
			return ""
		}
		var discard json.RawMessage
		if err := dec.Decode(&discard); err != nil {
			return ""
		}
		if _, exists := accounts[key]; exists {
			return key
		}
	}
	return ""
}

func firstKey(accounts map[string]accountEntry) string {
	keys := make([]string, 0, len(accounts))
	for key := range accounts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}

func (s *CredentialStore) write(payload credentialFile) error {
	if payload.Accounts == nil {
		payload.Accounts = map[string]accountEntry{}
	}
	return writeJSONAtomic(s.path, payload)
}

func (s *CredentialStore) Load() (Credentials, bool) {
	payload := s.read()
	entry, ok := payload.Accounts[payload.Active]
	if !ok {
		return Credentials{}, false
	}
	credentials := credentialsFrom(entry)
	if !credentials.IsConfigured() {
		return Credentials{}, false
	}
	return credentials, true
}

// LoadByKey 按账号 key（fingerprint）返回凭据，供启动期补测指定账号身份。
// key 不存在或凭据未配置时返回 false。
func (s *CredentialStore) LoadByKey(key string) (Credentials, bool) {
	payload := s.read()
	entry, ok := payload.Accounts[key]
	if !ok {
		return Credentials{}, false
	}
	credentials := credentialsFrom(entry)
	if !credentials.IsConfigured() {
		return Credentials{}, false
	}
	return credentials, true
}

func (s *CredentialStore) ActiveKey() string {
	return s.read().Active
}

func (s *CredentialStore) ActiveLabel() string {
	payload := s.read()
	return payload.Accounts[payload.Active].Label
}

func (s *CredentialStore) ActiveIdentity() string {
	payload := s.read()
	return payload.Accounts[payload.Active].Identity
}

// AccountIdentities 返回所有账号的 fingerprint → identity 映射。
// identity 为空的账号也会出现在映射中（值为空串），供调用方判断是否需要归并。
func (s *CredentialStore) AccountIdentities() map[string]string {
	payload := s.read()
	out := make(map[string]string, len(payload.Accounts))
	for key, entry := range payload.Accounts {
		out[key] = strings.TrimSpace(entry.Identity)
	}
	return out
}

func (s *CredentialStore) ListAccounts() []AccountSummary {
	payload := s.read()
	items := make([]AccountSummary, 0, len(payload.Accounts))
	for key, entry := range payload.Accounts {
		credentials := credentialsFrom(entry)
		if !credentials.IsConfigured() {
			continue
		}
		items = append(items, AccountSummary{
			Account:   key,
			Label:     entry.Label,
			UpdatedAt: entry.UpdatedAt,
			HasBearer: strings.TrimSpace(credentials.Bearer) != "",
			HasCookie: strings.TrimSpace(credentials.Cookie) != "",
			Active:    key == payload.Active,
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].UpdatedAt > items[j].UpdatedAt
	})
	return items
}

func (s *CredentialStore) Save(credentials Credentials, label string) (string, error) {
	return s.SaveWithIdentity(credentials, label, "")
}

func (s *CredentialStore) SaveWithIdentity(credentials Credentials, label, identity string) (string, error) {
	payload := s.read()
	key := s.fingerprint(credentials)
	if identity = strings.TrimSpace(identity); identity != "" {
		if matched := s.keyByIdentity(payload, identity); matched != "" {
			key = matched
		}
	}
	if existing, ok := payload.Accounts[key]; ok && label == "" {
		label = existing.Label
	}
	payload.Accounts[key] = entryFrom(credentials, label, "", identity)
	payload.Active = key
	if err := s.write(payload); err != nil {
		return "", err
	}
	return key, nil
}

func (s *CredentialStore) keyByIdentity(payload credentialFile, identity string) string {
	for key, entry := range payload.Accounts {
		if strings.TrimSpace(entry.Identity) == identity {
			return key
		}
	}
	return ""
}

func (s *CredentialStore) SetIdentity(key, identity string) error {
	payload := s.read()
	entry, ok := payload.Accounts[key]
	if !ok {
		return nil
	}
	entry.Identity = strings.TrimSpace(identity)
	payload.Accounts[key] = entry
	return s.write(payload)
}

func (s *CredentialStore) SetLabel(key, label string) error {
	payload := s.read()
	entry, ok := payload.Accounts[key]
	if !ok {
		return nil
	}
	entry.Label = label
	payload.Accounts[key] = entry
	return s.write(payload)
}

func (s *CredentialStore) Activate(key string) bool {
	payload := s.read()
	if _, ok := payload.Accounts[key]; !ok {
		return false
	}
	payload.Active = key
	_ = s.write(payload)
	return true
}

func (s *CredentialStore) Remove(key string) bool {
	payload := s.read()
	target := key
	if target == "" {
		target = payload.Active
	}
	if _, ok := payload.Accounts[target]; !ok {
		return false
	}
	delete(payload.Accounts, target)
	if payload.Active == target {
		payload.Active = firstKey(payload.Accounts)
	}
	_ = s.write(payload)
	return true
}