package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/goccy/go-yaml"
)

type Config struct {
	GitHubToken string                        `yaml:"github_token,omitempty"`
	Packages    map[string]installationRecord `yaml:"packages,omitempty"`
}

var (
	configMutex     sync.Mutex
	cachedConfig    Config
	configLoaded    bool
	configLoadError error
)

func ConfigPath() (string, error) {
	home, err := UserHomeDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(home, ".config", "tap.yml"), nil
}

func ReadConfig() (Config, error) {
	configMutex.Lock()
	defer configMutex.Unlock()

	return readConfig()
}

// Callers hold configMutex and treat returned package maps as immutable snapshots.
func readConfig() (Config, error) {
	if !configLoaded {
		cachedConfig, configLoadError = loadConfig()
		configLoaded = true
	}

	return cachedConfig, configLoadError
}

func loadConfig() (Config, error) {
	path, err := ConfigPath()
	if err != nil {
		return Config{}, err
	}

	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, nil
	}

	if err != nil {
		return Config{}, err
	}

	defer file.Close()

	var config Config

	decoder := yaml.NewDecoder(file, yaml.Strict())

	err = decoder.Decode(&config)
	if errors.Is(err, io.EOF) {
		return Config{}, nil
	}

	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}

	var extra any

	err = decoder.Decode(&extra)
	if !errors.Is(err, io.EOF) {
		return Config{}, fmt.Errorf("%s: expected a single YAML document", path)
	}

	return config, nil
}

// Callers hold configMutex and copy package maps before modifying them.
func writeConfig(config Config) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}

	directory := filepath.Dir(path)

	err = os.MkdirAll(directory, 0755)
	if err != nil {
		return writeError(err)
	}

	err = ChownToInvokingUser(directory)
	if err != nil {
		return writeError(err)
	}

	file, err := os.CreateTemp(directory, ".tap-*")
	if err != nil {
		return writeError(err)
	}

	defer os.Remove(file.Name())

	encodeErr := yaml.NewEncoder(file).Encode(config)

	syncErr := file.Sync()
	closeErr := file.Close()

	err = errors.Join(encodeErr, syncErr, closeErr)
	if err != nil {
		return err
	}

	err = os.Chmod(file.Name(), 0600)
	if err != nil {
		return err
	}

	err = ChownToInvokingUser(file.Name())
	if err != nil {
		return err
	}

	err = ReplaceFile(file.Name(), path)
	if err != nil {
		return writeError(err)
	}

	cachedConfig = config
	configLoadError = nil
	configLoaded = true

	return nil
}
