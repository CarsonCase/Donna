package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

type FocusPrompt struct {
	ID          int      `json:"id"`
	Prompt      string   `json:"prompt"`
	ModuleCalls []string `json:"moduleCalls,omitempty"`
	Model       string   `json:"model,omitempty"`
}

type FocusStore struct {
	mu       sync.RWMutex
	prompts  []FocusPrompt
	filePath string
	nextID   int
}

func NewFocusStore(baseDir string) (*FocusStore, error) {
	fp := filepath.Join(baseDir, "focus_prompts.json")
	store := &FocusStore{filePath: fp}

	data, err := os.ReadFile(fp)
	if err != nil {
		if os.IsNotExist(err) {
			store.prompts = []FocusPrompt{}
			store.nextID = 1
			return store, store.save()
		}
		return nil, fmt.Errorf("reading focus_prompts.json: %w", err)
	}

	if err := json.Unmarshal(data, &store.prompts); err != nil {
		return nil, fmt.Errorf("parsing focus_prompts.json: %w", err)
	}

	// Determine next ID
	for _, p := range store.prompts {
		if p.ID >= store.nextID {
			store.nextID = p.ID + 1
		}
	}

	return store, nil
}

func (s *FocusStore) GetAll() []FocusPrompt {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]FocusPrompt, len(s.prompts))
	copy(out, s.prompts)
	return out
}

func (s *FocusStore) Get(id int) (FocusPrompt, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.prompts {
		if p.ID == id {
			return p, true
		}
	}
	return FocusPrompt{}, false
}

func (s *FocusStore) Add(prompt string) (FocusPrompt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	fp := FocusPrompt{
		ID:     s.nextID,
		Prompt: prompt,
	}
	s.nextID++
	s.prompts = append(s.prompts, fp)
	return fp, s.save()
}

func (s *FocusStore) Remove(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i, p := range s.prompts {
		if p.ID == id {
			s.prompts = append(s.prompts[:i], s.prompts[i+1:]...)
			return s.save()
		}
	}
	return fmt.Errorf("focus prompt %d not found", id)
}

func (s *FocusStore) AddModuleCall(id int, moduleCall string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i, p := range s.prompts {
		if p.ID == id {
			s.prompts[i].ModuleCalls = append(s.prompts[i].ModuleCalls, moduleCall)
			return s.save()
		}
	}
	return fmt.Errorf("focus prompt %d not found", id)
}

func (s *FocusStore) ClearModuleCalls(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i, p := range s.prompts {
		if p.ID == id {
			s.prompts[i].ModuleCalls = nil
			return s.save()
		}
	}
	return fmt.Errorf("focus prompt %d not found", id)
}

func (s *FocusStore) save() error {
	data, err := json.MarshalIndent(s.prompts, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.filePath, data, 0644)
}
