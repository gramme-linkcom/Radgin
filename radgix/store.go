package radgix

import (
	"encoding/json"
	"os"
	"path/filepath"
	"radgin/i18n"
	"sort"
	"sync"
)

// Dir is where extensions live: <config>/radgin/extensions (RADGIX_DIR moves
// it, for the tests).
func Dir() string {
	if d := os.Getenv("RADGIX_DIR"); d != "" {
		return d
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "radgin", "extensions")
}

// State is what the user decided about one extension.
type State struct {
	Enabled  bool     `json:"enabled"`
	Approved []string `json:"approved,omitempty"` // the permissions the user accepted
	Version  string   `json:"version,omitempty"`
	Sum      string   `json:"sum,omitempty"` // the SHA-256 of the pack it came from
}

// Installed is one extension on disk with its state.
type Installed struct {
	Manifest Manifest
	Dir      string
	State    State
	Err      string // why it cannot be loaded (broken manifest, …)
}

// Store keeps the states in root/state.json.
type Store struct {
	Root string
	mu   sync.Mutex
}

// NewStore returns the store of Dir().
func NewStore() *Store { return &Store{Root: Dir()} }

func (s *Store) stateFile() string { return filepath.Join(s.Root, "state.json") }

func (s *Store) load() map[string]State {
	m := map[string]State{}
	if b, err := os.ReadFile(s.stateFile()); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

func (s *Store) save(m map[string]State) error {
	if err := os.MkdirAll(s.Root, 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	tmp := s.stateFile() + ".new"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.stateFile())
}

// List reads every extension folder. A broken one is listed with Err.
func (s *Store) List() []Installed {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.load()
	ents, _ := os.ReadDir(s.Root)
	var out []Installed
	for _, e := range ents {
		if !e.IsDir() || e.Name()[0] == '.' {
			continue
		}
		dir := filepath.Join(s.Root, e.Name())
		it := Installed{Dir: dir, State: st[e.Name()]}
		b, err := os.ReadFile(filepath.Join(dir, "extension.json"))
		if err == nil {
			it.Manifest, err = ParseManifest(b)
		}
		if err != nil {
			it.Manifest.ID, it.Manifest.Name = e.Name(), e.Name()
			it.Err, it.State.Enabled = err.Error(), false
		} else if it.Manifest.ID != e.Name() {
			it.Err, it.State.Enabled = i18n.T("フォルダー名と id が違います"), false
		}
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Manifest.Name < out[j].Manifest.Name })
	return out
}

// Update changes the state of one extension.
func (s *Store) Update(id string, f func(*State)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.load()
	st := m[id]
	f(&st)
	m[id] = st
	return s.save(m)
}

// Remove deletes the extension and its state.
func (s *Store) Remove(id string) error {
	if !idRe.MatchString(id) {
		return os.ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.load()
	delete(m, id)
	if err := s.save(m); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(s.Root, id))
}

// Granted returns the permissions that are both asked for and accepted.
func (it Installed) Granted() []string {
	var g []string
	for _, p := range it.Manifest.Permissions {
		for _, a := range it.State.Approved {
			if p == a {
				g = append(g, p)
			}
		}
	}
	return g
}

// WriteScaffold creates the folder root/<id> with the files of a new
// extension. It refuses an id that is taken or not valid.
func WriteScaffold(root, id, name string) (string, error) {
	if !idRe.MatchString(id) {
		return "", os.ErrInvalid
	}
	dir := filepath.Join(root, id)
	if _, err := os.Stat(dir); err == nil {
		return "", os.ErrExist
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for n, c := range ScaffoldFiles(id, name) {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o644); err != nil {
			os.RemoveAll(dir)
			return "", err
		}
	}
	return dir, nil
}

func mustJSON(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b) + "\n"
}
