package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
)

// Default configuration and server bounds (DashboardPRD.md §4.7, §8.1, §8.2).
const (
	DefaultPort           = 8765
	DefaultCPUPool        = 2
	MinCPUPool            = 1
	MaxCPUPool            = 16
	DefaultDiskQuotaBytes = int64(5) << 30  // 5 GiB
	MinDiskQuotaBytes     = int64(64) << 20 // 64 MiB
	DefaultMaxUploadBytes = int64(1) << 30  // 1 GiB
	DefaultTimeoutSec     = 300
	MaxTimeoutSec         = 86400
	DefaultWarnCU         = 25.0
	DefaultSoftBlockCU    = 30.0
	DefaultLowBalanceCU   = 5.0
	DefaultDevOrigin      = "http://127.0.0.1:5173"
	DefaultDataDir        = ".cockpit-data"
	DefaultStoreKind      = "jsonl"

	ThemeDark         = "dark"
	ThemeHighContrast = "high-contrast"
)

// ColabConfig stores opt-in Google Colab settings and CU budget thresholds (0 CU by default).
type ColabConfig struct {
	ColabEnabled  bool    `json:"colab_enabled"`
	WarnCU        float64 `json:"warn_cu"`
	SoftBlockCU   float64 `json:"soft_block_cu"`
	BudgetResetAt string  `json:"budget_reset_at,omitempty"`
	ConfigPath    string  `json:"config_path,omitempty"`
}

// Config holds persisted user preferences stored in .cockpit-data/config.json.
type Config struct {
	Theme             string `json:"theme"`
	CPUPool           int    `json:"cpu_pool"`
	DefaultTimeoutSec int    `json:"default_timeout_sec"`
	DiskQuotaBytes    int64  `json:"disk_quota_bytes"`
	ColabConfig
}

// ServerOptions holds CLI runtime flags for cmd/cockpit (strict loopback, no --addr/--allow-remote).
type ServerOptions struct {
	Port           int    `json:"port"`
	OpenBrowser    bool   `json:"open_browser"`
	DataDir        string `json:"data_dir"`
	RepoRoot       string `json:"repo_root"`
	MaxUploadBytes int64  `json:"max_upload_bytes"`
	Dev            bool   `json:"dev"`
	DevOrigin      string `json:"dev_origin"`
	StoreKind      string `json:"store_kind,omitempty"`
}

// DefaultConfig returns the safe local-first 0-CU default configuration.
func DefaultConfig() Config {
	return Config{
		Theme:             ThemeDark,
		CPUPool:           DefaultCPUPool,
		DefaultTimeoutSec: DefaultTimeoutSec,
		DiskQuotaBytes:    DefaultDiskQuotaBytes,
		ColabConfig: ColabConfig{
			ColabEnabled: false,
			WarnCU:       DefaultWarnCU,
			SoftBlockCU:  DefaultSoftBlockCU,
		},
	}
}

// DefaultServerOptions returns the default loopback server CLI options.
func DefaultServerOptions() ServerOptions {
	return ServerOptions{
		Port:           DefaultPort,
		OpenBrowser:    true,
		DataDir:        DefaultDataDir,
		MaxUploadBytes: DefaultMaxUploadBytes,
		Dev:            false,
		DevOrigin:      DefaultDevOrigin,
		StoreKind:      DefaultStoreKind,
	}
}

// ValidateColabConfig checks CU threshold invariants.
func ValidateColabConfig(cfg ColabConfig) error {
	if math.IsNaN(cfg.WarnCU) || math.IsInf(cfg.WarnCU, 0) || cfg.WarnCU < 0 {
		return fmt.Errorf("warn_cu must be a finite number >= 0, got %v", cfg.WarnCU)
	}
	if math.IsNaN(cfg.SoftBlockCU) || math.IsInf(cfg.SoftBlockCU, 0) || cfg.SoftBlockCU < cfg.WarnCU {
		return fmt.Errorf("soft_block_cu (%v) must be a finite number >= warn_cu (%v)", cfg.SoftBlockCU, cfg.WarnCU)
	}
	return nil
}

// Validate checks all bounds and invariants of Config.
func Validate(cfg Config) error {
	if cfg.Theme != ThemeDark && cfg.Theme != ThemeHighContrast {
		return fmt.Errorf("theme must be %q or %q, got %q", ThemeDark, ThemeHighContrast, cfg.Theme)
	}
	if cfg.CPUPool < MinCPUPool || cfg.CPUPool > MaxCPUPool {
		return fmt.Errorf("cpu_pool must be in [%d, %d], got %d", MinCPUPool, MaxCPUPool, cfg.CPUPool)
	}
	if cfg.DefaultTimeoutSec < 1 || cfg.DefaultTimeoutSec > MaxTimeoutSec {
		return fmt.Errorf("default_timeout_sec must be in [1, %d], got %d", MaxTimeoutSec, cfg.DefaultTimeoutSec)
	}
	if cfg.DiskQuotaBytes < MinDiskQuotaBytes {
		return fmt.Errorf("disk_quota_bytes must be >= %d (64 MiB), got %d", MinDiskQuotaBytes, cfg.DiskQuotaBytes)
	}
	if err := ValidateColabConfig(cfg.ColabConfig); err != nil {
		return err
	}
	return nil
}

// ValidateServerOptions checks CLI server options (port 0 is allowed for tests).
func ValidateServerOptions(opts ServerOptions) error {
	if opts.Port < 0 || opts.Port > 65535 {
		return fmt.Errorf("port must be in [0, 65535], got %d", opts.Port)
	}
	if opts.MaxUploadBytes <= 0 {
		return fmt.Errorf("max_upload_bytes must be > 0, got %d", opts.MaxUploadBytes)
	}
	if opts.StoreKind != "" && opts.StoreKind != "jsonl" && opts.StoreKind != "sqlite" {
		return fmt.Errorf("store_kind must be \"jsonl\" or \"sqlite\", got %q", opts.StoreKind)
	}
	return nil
}

// Load reads and validates Config from path. If the file does not exist, DefaultConfig() is returned.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DefaultConfig(), nil
		}
		return Config{}, fmt.Errorf("read config %q: %w", path, err)
	}

	cfg := DefaultConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("decode config %q: %w", path, err)
	}
	if err := Validate(cfg); err != nil {
		return Config{}, fmt.Errorf("invalid config %q: %w", path, err)
	}
	return cfg, nil
}

// Save validates cfg and writes it atomically to path via a temporary file and os.Rename.
func Save(path string, cfg Config) error {
	if err := Validate(cfg); err != nil {
		return fmt.Errorf("validate config: %w", err)
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config directory %q: %w", dir, err)
	}

	payload, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	payload = append(payload, '\n')

	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp config file: %w", err)
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpPath)
		}
	}()

	_ = tmp.Chmod(0o600)
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp config file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp config file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp config file: %w", err)
	}

	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename temp config file to %q: %w", path, err)
	}
	committed = true
	return nil
}
