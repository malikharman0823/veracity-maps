package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/malikharman0823/veracity-maps/services/raster"
)

// FileRecord stores metadata and disk paths for an uploaded raster or PDF.
type FileRecord struct {
	ID              string             `json:"id"`
	OriginalName    string             `json:"original_name"`
	FileSize        int64              `json:"file_size"`
	SourcePath      string             `json:"-"`
	WorkDir         string             `json:"-"`
	RenderPath      string             `json:"-"`
	GeorefTIFFPath  string             `json:"-"`
	Preview4326Path string             `json:"-"`
	Info            *raster.RasterInfo `json:"info"`
	CreatedAt       time.Time          `json:"created_at"`
}

// JobStatus represents the lifecycle state of an export job.
type JobStatus string

const (
	StatusPending   JobStatus = "pending"
	StatusRunning   JobStatus = "running"
	StatusCompleted JobStatus = "completed"
	StatusFailed    JobStatus = "failed"
	StatusCancelled JobStatus = "cancelled"
)

// JobRecord tracks progress and output for an async URL or raster export job.
type JobRecord struct {
	ID          string             `json:"id"`
	InputType   string             `json:"input_type"`
	LayerName   string             `json:"layer_name"`
	LayerID     string             `json:"layer_id"`
	Status      JobStatus          `json:"status"`
	Stage       string             `json:"stage"`
	Done        int                `json:"done"`
	Total       int                `json:"total"`
	FailedTiles int                `json:"failed_tiles"`
	Percent     int                `json:"percent"`
	Bounds      []float64          `json:"bounds,omitempty"`
	CRS         string             `json:"crs"`
	MinZoom     int                `json:"min_zoom"`
	MaxZoom     int                `json:"max_zoom"`
	FileSize    int64              `json:"file_size,omitempty"`
	Error       string             `json:"error,omitempty"`
	WorkDir     string             `json:"-"`
	ArchivePath string             `json:"-"`
	Cancel      context.CancelFunc `json:"-"`
	CreatedAt   time.Time          `json:"created_at"`
	UpdatedAt   time.Time          `json:"updated_at"`
}

// Manager stores temporary file records and export jobs in memory.
type Manager struct {
	mu      sync.RWMutex
	rootDir string
	files   map[string]*FileRecord
	jobs    map[string]*JobRecord
}

// NewManager creates a Manager backed by a temporary workspace directory.
func NewManager() (*Manager, error) {
	root, err := os.MkdirTemp("", "veracity-baselayer-*")
	if err != nil {
		return nil, err
	}
	return &Manager{
		rootDir: root,
		files:   make(map[string]*FileRecord),
		jobs:    make(map[string]*JobRecord),
	}, nil
}

// NewID generates a random 16-character hex identifier.
func NewID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (m *Manager) RootDir() string {
	return m.rootDir
}

func (m *Manager) PutFile(f *FileRecord) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[f.ID] = f
}

func (m *Manager) GetFile(id string) (*FileRecord, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	f, ok := m.files[id]
	return f, ok
}

func (m *Manager) PutJob(j *JobRecord) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.jobs[j.ID] = j
}

func (m *Manager) GetJob(id string) (*JobRecord, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	j, ok := m.jobs[id]
	if !ok {
		return nil, false
	}
	cp := *j
	return &cp, true
}

func (m *Manager) UpdateJob(id string, fn func(*JobRecord)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		fn(j)
		j.UpdatedAt = time.Now().UTC()
	}
}

func (m *Manager) DeleteJob(id string) bool {
	m.mu.Lock()
	j, ok := m.jobs[id]
	if ok {
		if j.Cancel != nil {
			j.Cancel()
		}
		delete(m.jobs, id)
	}
	m.mu.Unlock()

	if ok && j.WorkDir != "" {
		_ = os.RemoveAll(j.WorkDir)
	}
	return ok
}

func (m *Manager) CreateJobDir(id string) (string, error) {
	dir := filepath.Join(m.rootDir, "jobs", id)
	return dir, os.MkdirAll(dir, 0o755)
}

func (m *Manager) CreateFileDir(id string) (string, error) {
	dir := filepath.Join(m.rootDir, "files", id)
	return dir, os.MkdirAll(dir, 0o755)
}
