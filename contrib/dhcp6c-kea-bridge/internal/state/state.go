package state

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type InterfaceState struct {
	LastReason  string   `json:"last_reason"`
	Delegated   []string `json:"delegated"`
	DesiredHash string   `json:"desired_hash"`
	LastApplied string   `json:"last_applied"`
	LastResult  string   `json:"last_result"`
}

type Document struct {
	Interfaces map[string]InterfaceState `json:"interfaces"`
}

type StateStore struct {
	path string
	doc  Document
}

func New(path string) (*StateStore, error) {
	s := &StateStore{path: path, doc: Document{Interfaces: map[string]InterfaceState{}}}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *StateStore) Get(ifname string) InterfaceState {
	return s.doc.Interfaces[ifname]
}

func (s *StateStore) Put(ifname string, st InterfaceState) {
	st.LastApplied = time.Now().UTC().Format(time.RFC3339)
	s.doc.Interfaces[ifname] = st
}

func (s *StateStore) Save() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create state dir: %w", err)
	}
	b, err := json.MarshalIndent(s.doc, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("write temp state: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("replace state file: %w", err)
	}
	return nil
}

func (s *StateStore) load() error {
	b, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read state: %w", err)
	}
	if err := json.Unmarshal(b, &s.doc); err != nil {
		return fmt.Errorf("parse state: %w", err)
	}
	if s.doc.Interfaces == nil {
		s.doc.Interfaces = map[string]InterfaceState{}
	}
	for k, v := range s.doc.Interfaces {
		sort.Strings(v.Delegated)
		s.doc.Interfaces[k] = v
	}
	return nil
}
