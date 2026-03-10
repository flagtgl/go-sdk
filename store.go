package flags

import (
	"encoding/json"
	"sync"
)

// FlagConfig is a flag configuration received from the server.
type FlagConfig struct {
	Key        string          `json:"key"`
	FlagType   string          `json:"flag_type"`
	Variations json.RawMessage `json:"variations"`
	Config     *EnvConfig      `json:"config,omitempty"`
}

// EnvConfig is the environment-specific config for a flag.
type EnvConfig struct {
	On            bool            `json:"on"`
	OffVariation  int             `json:"off_variation"`
	Fallthrough   json.RawMessage `json:"fallthrough"`
	Targets       json.RawMessage `json:"targets"`
	Rules         json.RawMessage `json:"rules"`
	Prerequisites json.RawMessage `json:"prerequisites"`
	Version       int             `json:"version"`
}

// flagStore is a thread-safe in-memory store for flag configurations.
type flagStore struct {
	mu    sync.RWMutex
	flags map[string]FlagConfig
}

func newFlagStore() *flagStore {
	return &flagStore{
		flags: make(map[string]FlagConfig),
	}
}

func (s *flagStore) setAll(configs []FlagConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flags = make(map[string]FlagConfig, len(configs))
	for _, c := range configs {
		s.flags[c.Key] = c
	}
}

func (s *flagStore) get(key string) (FlagConfig, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.flags[key]
	return c, ok
}

func (s *flagStore) delete(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.flags, key)
}

func (s *flagStore) all() map[string]FlagConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make(map[string]FlagConfig, len(s.flags))
	for k, v := range s.flags {
		result[k] = v
	}
	return result
}
