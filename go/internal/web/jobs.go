package web

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

type jobState struct {
	Status         string
	Error          string
	Code           string
	Result         any
	GenerateTopics bool
	Port           int
	HasBearer      bool
	HasCookie      bool
	FinishedAt     time.Time
}

type jobManager struct {
	mu       sync.Mutex
	login    map[string]*jobState
	loginSeq []string
	sync     map[string]*jobState
	syncSeq  []string
}

func newJobManager() *jobManager {
	return &jobManager{
		login: map[string]*jobState{},
		sync:  map[string]*jobState{},
	}
}

func randomJobID() string {
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		return hex.EncodeToString([]byte(time.Now().String()))[:12]
	}
	return hex.EncodeToString(raw)
}

func (m *jobManager) startLogin(port int) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	jobID := randomJobID()
	m.login[jobID] = &jobState{Status: "running", Port: port}
	m.loginSeq = append(m.loginSeq, jobID)
	m.pruneLogin()
	return jobID
}

func (m *jobManager) finishLogin(jobID string, state *jobState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state.FinishedAt = time.Now()
	m.login[jobID] = state
}

func (m *jobManager) updateLoginPort(jobID string, port int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.login[jobID]
	if !ok || job.Status != "running" {
		return
	}
	job.Port = port
}

func (m *jobManager) loginStatus(jobID string) (*jobState, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.login[jobID]
	if !ok {
		return nil, false
	}
	snapshot := *job
	return &snapshot, true
}

func (m *jobManager) pruneLogin() {
	for len(m.loginSeq) > 20 {
		oldest := m.loginSeq[0]
		m.loginSeq = m.loginSeq[1:]
		delete(m.login, oldest)
	}
}

func (m *jobManager) startSync(generateTopics bool) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	jobID := randomJobID()
	m.sync[jobID] = &jobState{Status: "running", GenerateTopics: generateTopics}
	m.syncSeq = append(m.syncSeq, jobID)
	m.pruneSync()
	return jobID
}

func (m *jobManager) finishSync(jobID string, state *jobState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state.FinishedAt = time.Now()
	m.sync[jobID] = state
}

func (m *jobManager) syncStatus(jobID string) (*jobState, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.sync[jobID]
	if !ok {
		return nil, false
	}
	snapshot := *job
	return &snapshot, true
}

func (m *jobManager) pruneSync() {
	for len(m.syncSeq) > 20 {
		oldest := m.syncSeq[0]
		m.syncSeq = m.syncSeq[1:]
		delete(m.sync, oldest)
	}
}
