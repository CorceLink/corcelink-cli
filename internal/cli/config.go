package cli

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// config : le fichier de configuration (profils). La clé d'API y est gardée en clair, lisible par vous seul
// (dossier 0700, fichier 0600), comme les autres outils en ligne de commande des fournisseurs de cloud.
type config struct {
	Default  string              `json:"default_profile,omitempty"`
	Profiles map[string]*profile `json:"profiles"`
	path     string
}

type profile struct {
	APIKey   string `json:"api_key,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
	Lang     string `json:"lang,omitempty"`
	Output   string `json:"output,omitempty"`
}

// configPath : CORCELINK_CONFIG, sinon <dossier de configuration de l'utilisateur>/corcelink/config.json
// (~/.config sous Linux, ~/Library/Application Support sous macOS, %AppData% sous Windows).
func configPath(env func(string) string) string {
	if p := env("CORCELINK_CONFIG"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "corcelink", "config.json")
}

func loadConfig(path string) (*config, error) {
	c := &config{Profiles: map[string]*profile{}, path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, err
	}
	if c.Profiles == nil {
		c.Profiles = map[string]*profile{}
	}
	c.path = path
	return c, nil
}

// save écrit le fichier d'un coup (fichier temporaire puis renommage), lisible par l'utilisateur seul.
func (c *config) save() error {
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-*.json")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, c.path); err != nil {
		return err
	}
	return os.Chmod(c.path, 0o600)
}

// profileName : --profile, puis CORCELINK_PROFILE, puis le profil par défaut, puis « default ».
func (c *config) profileName(flag string, env func(string) string) string {
	for _, v := range []string{flag, env("CORCELINK_PROFILE"), c.Default} {
		if v != "" {
			return v
		}
	}
	return "default"
}

func (c *config) profile(name string) *profile {
	if p, ok := c.Profiles[name]; ok && p != nil {
		return p
	}
	return &profile{}
}

func (c *config) ensure(name string) *profile {
	p, ok := c.Profiles[name]
	if !ok || p == nil {
		p = &profile{}
		c.Profiles[name] = p
	}
	return p
}

func (c *config) names() []string {
	out := make([]string, 0, len(c.Profiles))
	for n := range c.Profiles {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
