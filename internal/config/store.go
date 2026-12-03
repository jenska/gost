package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ConfigDirEnv overrides the base directory used for saved profiles and the
// last-used config. It exists mainly so tests can redirect config storage into a
// temporary directory.
const ConfigDirEnv = "GOST_CONFIG_DIR"

const lastConfigFile = "last.json"

// configHome resolves the base directory for GoST's local configuration.
func configHome() (string, error) {
	if dir := strings.TrimSpace(os.Getenv(ConfigDirEnv)); dir != "" {
		return dir, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate user config dir: %w", err)
	}
	return filepath.Join(base, "gost"), nil
}

// ProfileDir is the directory that holds saved configuration profiles.
func ProfileDir() (string, error) {
	home, err := configHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "profiles"), nil
}

// ToPatch renders the user-facing subset of the configuration as a flag-keyed
// map suitable for JSON serialisation and reloading through LoadConfigFile.
func (cfg *Config) ToPatch() map[string]any {
	patch := map[string]any{}
	for _, f := range fields {
		if !f.persist {
			continue
		}
		value := f.value(cfg).Get()
		if s, ok := value.(string); ok && s == "" {
			continue // unset image paths stay out of the file
		}
		patch[f.key] = value
	}
	return patch
}

// writeConfigFile saves the persisted settings of cfg as JSON at path,
// creating its directory first.
func writeConfigFile(path string, cfg *Config) error {
	data, err := json.MarshalIndent(cfg.ToPatch(), "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// SaveProfile writes cfg to <ProfileDir>/<name>.json.
func SaveProfile(name string, cfg *Config) error {
	if err := validateProfileName(name); err != nil {
		return err
	}
	dir, err := ProfileDir()
	if err != nil {
		return err
	}
	return writeConfigFile(filepath.Join(dir, name+".json"), cfg)
}

// LoadProfile reads the profile saved under name.
func LoadProfile(name string) (*Config, error) {
	if err := validateProfileName(name); err != nil {
		return nil, err
	}
	dir, err := ProfileDir()
	if err != nil {
		return nil, err
	}
	return LoadConfigFile(filepath.Join(dir, name+".json"))
}

// DeleteProfile removes the profile saved under name.
func DeleteProfile(name string) error {
	if err := validateProfileName(name); err != nil {
		return err
	}
	dir, err := ProfileDir()
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(dir, name+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// ListProfiles returns the sorted names of all saved profiles.
func ListProfiles() ([]string, error) {
	dir, err := ProfileDir()
	if err != nil {
		return nil, err
	}
	return listNames(dir, ".json")
}

// StateExt is the file extension of saved machine states.
const StateExt = ".gst"

// StateDir is the directory that holds saved machine states.
func StateDir() (string, error) {
	home, err := configHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "states"), nil
}

// StatePath is the file a machine state saved under name lives in.
func StatePath(name string) (string, error) {
	if err := validateProfileName(name); err != nil {
		return "", err
	}
	dir, err := StateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name+StateExt), nil
}

// ListStates returns the sorted names of all saved machine states.
func ListStates() ([]string, error) {
	dir, err := StateDir()
	if err != nil {
		return nil, err
	}
	return listNames(dir, StateExt)
}

// listNames returns the sorted base names of the files in dir with extension
// ext; a missing dir has none.
func listNames(dir, ext string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.EqualFold(filepath.Ext(entry.Name()), ext) {
			names = append(names, strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name())))
		}
	}
	sort.Strings(names)
	return names, nil
}

// SaveLastConfig records cfg as the configuration to pre-select next time the
// launcher opens.
func SaveLastConfig(cfg *Config) error {
	home, err := configHome()
	if err != nil {
		return err
	}
	return writeConfigFile(filepath.Join(home, lastConfigFile), cfg)
}

// LoadLastConfig returns the last configuration recorded by SaveLastConfig. The
// boolean is false when no usable record exists.
func LoadLastConfig() (*Config, bool) {
	home, err := configHome()
	if err != nil {
		return nil, false
	}
	cfg, err := LoadConfigFile(filepath.Join(home, lastConfigFile))
	if err != nil {
		return nil, false
	}
	return cfg, true
}

func validateProfileName(name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("profile name is required")
	}
	if name != filepath.Base(name) || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("invalid profile name %q", name)
	}
	if strings.HasPrefix(name, ".") {
		return fmt.Errorf("invalid profile name %q", name)
	}
	return nil
}
