// Package codesearch manages small, disposable revision-bound indexes. It
// does not authorize repository access; callers must recheck every request.
package codesearch

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	_ "github.com/glebarez/go-sqlite"
)

const (
	MaxFileBytes   = 128 << 10
	MaxSourceBytes = 4 << 20
	MaxFiles       = 300
	MaxMatches     = 50
	// SQLite's base database and trigram index share this page limit.
	maxPages   = 6144
	maxEntries = 4
	ttl        = 15 * time.Minute
)

var ErrBusy = errors.New("another code search index is being built")
var ErrNotReady = errors.New("the selected code search index is not ready")
var ErrQuery = errors.New("search must contain 3–128 characters on one line")

type Key struct{ Actor, Repository, Native, Branch, Revision, Folder string }

type Coverage struct {
	Indexed     int   `json:"indexed"`
	SourceBytes int64 `json:"source_bytes"`
	Excluded    int   `json:"excluded"`
	Limited     int   `json:"limited"`
}

type Status struct {
	Stage    string   `json:"stage"`
	Revision string   `json:"revision"`
	Folder   string   `json:"folder"`
	Coverage Coverage `json:"coverage"`
}

type Match struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

type indexEntry struct {
	status Status
	db     *sql.DB
	until  time.Time
}

// Builder adds ordinary files at an already verified pin. A non-nil error
// prevents publication of its index. The repository adapter owns coverage.
type Builder func(context.Context, func(path string, data []byte) error) (Coverage, error)

type Manager struct {
	ctx     context.Context
	mu      sync.Mutex
	entries map[Key]*indexEntry
	running bool
}

func openIndex(ctx context.Context) (*sql.DB, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	for _, stmt := range []string{"PRAGMA page_size=4096", "PRAGMA max_page_count=6144", "PRAGMA temp_store=MEMORY", "CREATE VIRTUAL TABLE source USING fts5(path UNINDEXED, text, tokenize='trigram case_sensitive 1')"} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	var pages int
	if err := db.QueryRowContext(ctx, "PRAGMA max_page_count").Scan(&pages); err != nil || pages != maxPages {
		_ = db.Close()
		return nil, errors.New("SQLite index page cap unavailable")
	}
	return db, nil
}

func New(ctx context.Context) (*Manager, error) {
	probe, err := openIndex(ctx)
	if err != nil {
		return nil, err
	}
	_ = probe.Close()
	manager := &Manager{ctx: ctx, entries: make(map[Key]*indexEntry)}
	go manager.sweep()
	return manager, nil
}

func (m *Manager) sweep() {
	timer := time.NewTicker(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-m.ctx.Done():
			m.mu.Lock()
			for key, value := range m.entries {
				m.drop(key, value)
			}
			m.mu.Unlock()
			return
		case now := <-timer.C:
			m.mu.Lock()
			m.expire(now)
			m.mu.Unlock()
		}
	}
}

func (m *Manager) expire(now time.Time) {
	for key, value := range m.entries {
		if value.status.Stage != "building" && !now.Before(value.until) {
			m.drop(key, value)
		}
	}
}

func (m *Manager) drop(key Key, value *indexEntry) {
	delete(m.entries, key)
	if value.db != nil {
		_ = value.db.Close()
	}
}

func (m *Manager) Start(key Key, build Builder) (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	m.expire(now)
	if current := m.entries[key]; current != nil && current.status.Stage != "failed" {
		return current.status, nil
	}
	if m.running || m.ctx.Err() != nil {
		return Status{}, ErrBusy
	}
	if old := m.entries[key]; old != nil {
		m.drop(key, old)
	}
	if len(m.entries) >= maxEntries {
		var oldestKey Key
		var oldest *indexEntry
		for k, e := range m.entries {
			if oldest == nil || e.until.Before(oldest.until) {
				oldestKey, oldest = k, e
			}
		}
		m.drop(oldestKey, oldest)
	}
	m.running = true
	entry := &indexEntry{status: Status{Stage: "building", Revision: key.Revision, Folder: key.Folder}}
	m.entries[key] = entry
	initial := entry.status
	go m.run(key, entry, build)
	return initial, nil
}

func (m *Manager) run(key Key, entry *indexEntry, build Builder) {
	ctx, cancel := context.WithTimeout(m.ctx, 60*time.Second)
	defer cancel()
	db, err := openIndex(ctx)
	var coverage Coverage
	if err == nil {
		var files int
		var bytes int64
		coverage, err = build(ctx, func(path string, data []byte) error {
			if len(data) > MaxFileBytes || files >= MaxFiles || bytes+int64(len(data)) > MaxSourceBytes {
				return errors.New("index source budget exceeded")
			}
			files++
			bytes += int64(len(data))
			_, err := db.ExecContext(ctx, "INSERT INTO source(path,text) VALUES(?,?)", path, string(data))
			return err
		})
		coverage.Indexed, coverage.SourceBytes = files, bytes
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.running = false
	entry.until = time.Now().Add(ttl)
	if err != nil || ctx.Err() != nil || m.entries[key] != entry {
		if db != nil {
			_ = db.Close()
		}
		entry.status.Stage = "failed"
		return
	}
	entry.status.Stage, entry.status.Coverage = "ready", coverage
	entry.db = db
}

func (m *Manager) Status(key Key) Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	if value := m.entries[key]; value != nil && (value.status.Stage == "building" || time.Now().Before(value.until)) {
		return value.status
	}
	return Status{Stage: "missing", Revision: key.Revision, Folder: key.Folder}
}

func Validate(query string) error {
	n := utf8.RuneCountInString(query)
	if n < 3 || n > 128 || !utf8.ValidString(query) || strings.ContainsAny(query, "\n\r\x00") || strings.TrimSpace(query) == "" {
		return ErrQuery
	}
	return nil
}

func (m *Manager) Search(ctx context.Context, key Key, query string) ([]Match, bool, error) {
	if err := Validate(query); err != nil {
		return nil, false, err
	}
	m.mu.Lock()
	entry := m.entries[key]
	if entry == nil || entry.db == nil || !time.Now().Before(entry.until) {
		m.mu.Unlock()
		return nil, false, ErrNotReady
	}
	db := entry.db
	m.mu.Unlock()
	// FTS literal quotes are escaped independently of SQL value binding.
	phrase := "\"" + strings.ReplaceAll(query, "\"", "\"\"") + "\""
	rows, err := db.QueryContext(ctx, "SELECT path,text FROM source WHERE source MATCH ? ORDER BY rowid LIMIT ?", phrase, MaxMatches+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	items := make([]Match, 0)
	examined := 0
	for rows.Next() {
		examined++
		var path, text string
		if err := rows.Scan(&path, &text); err != nil {
			return nil, false, err
		}
		if match, ok := firstLine(path, text, query); ok {
			items = append(items, match)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	if len(items) > MaxMatches {
		return items[:MaxMatches], true, nil
	}
	return items, examined > MaxMatches, nil
}

func firstLine(path, text, query string) (Match, bool) {
	i := strings.Index(text, query)
	if i < 0 {
		return Match{}, false
	}
	base := strings.LastIndexByte(text[:i], '\n') + 1
	relEnd := strings.IndexByte(text[i:], '\n')
	end := len(text)
	if relEnd >= 0 {
		end = i + relEnd
	}
	start, tail := i-80, i+len(query)+80
	if start < base {
		start = base
	}
	if tail > end {
		tail = end
	}
	for start < i && !utf8.RuneStart(text[start]) {
		start++
	}
	for tail > i+len(query) && tail < end && !utf8.RuneStart(text[tail]) {
		tail--
	}
	prefix, suffix := "", ""
	if start > base {
		prefix = "…"
	}
	if tail < end {
		suffix = "…"
	}
	return Match{Path: path, Line: strings.Count(text[:base], "\n") + 1, Text: prefix + strings.TrimSuffix(text[start:tail], "\r") + suffix}, true
}
