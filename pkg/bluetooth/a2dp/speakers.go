package a2dp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/ygelfand/libcountertop/pkg/bluetooth/pair"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

type Speaker struct {
	Address     string `json:"address"`
	Name        string `json:"name,omitempty"`
	Autoconnect bool   `json:"autoconnect"`
	Trim        int    `json:"trim"`
	InRoom      bool   `json:"in_room"`
	Offset      int    `json:"offset_ms"`
}

type speakers struct {
	path string

	List []Speaker `json:"speakers"`
}

func loadSpeakers(path string) speakers {
	s := speakers{path: path}
	if path == "" {
		return s
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return speakers{path: path}
	}
	s.List = slices.DeleteFunc(s.List, func(sp Speaker) bool {
		_, err := pair.Parse(sp.Address)
		return err != nil
	})
	return s
}

func (s *speakers) save() error {
	if s.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("a2dp: %w", err)
	}
	return safe.WriteFile(s.path, data, 0o600)
}

func (s *speakers) find(address string) *Speaker {
	for i := range s.List {
		if s.List[i].Address == address {
			return &s.List[i]
		}
	}
	return nil
}

func (s *speakers) remember(address string) *Speaker {
	if sp := s.find(address); sp != nil {
		return sp
	}
	s.List = append(s.List, Speaker{Address: address, Autoconnect: true})
	return &s.List[len(s.List)-1]
}

func (s *speakers) forget(address string) {
	s.List = slices.DeleteFunc(s.List, func(sp Speaker) bool { return sp.Address == address })
}
