// Package config loads kubeproject's runtime configuration from a YAML file.
package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Provider identifies which cloud registry adaptor a target belongs to.
type Provider string

const (
	ProviderAWS   Provider = "aws"
	ProviderAzure Provider = "azure"
	ProviderGCP   Provider = "gcp"
)

// Image identifies a single image to scan within a registry.
type Image struct {
	Repository string `yaml:"repository"`
	Tag        string `yaml:"tag,omitempty"`
	Hash       string `yaml:"hash,omitempty"`
}

// Target is one registry to scan, along with the images inside it to check.
type Target struct {
	Provider Provider `yaml:"provider"`
	Registry string   `yaml:"registry"`
	Images   []Image  `yaml:"images"`
}

// ClusterWatch discovers images to scan by listing running pods instead of
// (or in addition to) the static Targets list.
type ClusterWatch struct {
	Enabled      bool   `yaml:"enabled"`
	KubeContext  string `yaml:"kubeContext"`
	Namespace    string `yaml:"namespace"` // empty = all namespaces
	PollInterval string `yaml:"pollInterval"`
}

// Config is the full kubeproject configuration.
type Config struct {
	// Targets are statically configured registries/images to scan.
	Targets []Target `yaml:"targets"`

	ClusterWatch ClusterWatch `yaml:"clusterWatch"`

	// ScanInterval controls how often configured/discovered images are
	// re-scanned. Empty means scan once at startup only.
	ScanInterval string `yaml:"scanInterval"`

	// ListenAddr is the HTTP address for the API + dashboard server.
	ListenAddr string `yaml:"listenAddr"`
}

// Load reads and parses a YAML config file at path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config %s: %w", path, err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing config %s: %w", path, err)
	}

	if cfg.ListenAddr == "" {
		cfg.ListenAddr = ":8080"
	}

	return &cfg, nil
}
