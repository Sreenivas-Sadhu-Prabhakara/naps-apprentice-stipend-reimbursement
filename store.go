package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/naps-apprentice-stipend-reimbursement/internal/naps"
)

// Store keeps the log in memory and on disk in one plain JSON file. Writes go
// to a temporary file in the same directory and are renamed over the old one,
// so a crash or a full disk leaves the previous good file intact.
type Store struct {
	mu       sync.RWMutex
	path     string
	register *naps.Register
	broken   string // why the chain does not verify; writes are refused while set
}

// OpenStore loads the data file, or starts an empty register if there is none
// yet. An empty, cut-off or unreadable file is refused with what to do, never
// opened as an empty register.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, register: naps.New()}
	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("the data file %s is empty: put your backup copy in its place, or move the file away to start a new register", absolute)
	}
	var log naps.Log
	if err := json.Unmarshal(raw, &log); err != nil {
		return nil, fmt.Errorf("the data file %s is damaged or cut off (%v): put your backup copy in its place", absolute, err)
	}
	if log.Entries == nil {
		return nil, fmt.Errorf("the data file %s holds no log: it is not this tool's file, or it is damaged", absolute)
	}
	register, err := naps.Load(log)
	if err != nil {
		return nil, fmt.Errorf("the data file %s cannot be replayed (%v): put your backup copy in its place", absolute, err)
	}
	s.register = register
	if i, why := log.Verify(); i >= 0 {
		s.broken = why
	}
	return s, nil
}

// Path is where the data file lives.
func (s *Store) Path() string { return s.path }

// Broken is why the hash chain does not verify, or empty when it does.
func (s *Store) Broken() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.broken
}

// Read runs fn against the register under a read lock.
func (s *Store) Read(fn func(r *naps.Register)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.register)
}

// Write runs fn against a copy, saves the copy, and only then makes it the
// register: if fn or the save fails, memory and disk keep what they had.
func (s *Store) Write(fn func(r *naps.Register) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.broken != "" {
		return fmt.Errorf("nothing can be added while the history does not verify (%s): restore your backup of %s", s.broken, s.path)
	}
	entries := append([]naps.Entry(nil), s.register.Log.Entries...)
	next, err := naps.Load(naps.Log{Entries: entries})
	if err != nil {
		return err
	}
	if err := fn(next); err != nil {
		return err
	}
	if err := s.save(next.Log); err != nil {
		return err
	}
	s.register = next
	return nil
}

func (s *Store) save(log naps.Log) error {
	raw, err := json.MarshalIndent(log, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the register: %w", err)
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened
	// Apprentices' names, registration numbers and stipends: readable by the
	// file's owner and nobody else.
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
