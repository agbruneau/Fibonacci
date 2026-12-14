package bench

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Calibration profile schema version, TTL, defaults, and hard clamping bounds.
const (
	ProfileSchemaVersion = 1
	ProfileTTL           = 7 * 24 * time.Hour

	DefaultAutoCUDAMinN uint64 = 100_000_000
	MinAutoCUDAMinN     uint64 = 10_000_000
	MaxAutoCUDAMinN     uint64 = 500_000_000

	DefaultToom3Limbs = 384
	MinToom3Limbs     = 128
	MaxToom3Limbs     = 2048

	DefaultNTTLimbs24T = 4096
	MinNTTLimbs24T     = 4096
	MaxNTTLimbs24T     = 32768
)

// HostSignature binds a calibrated profile to a specific CPU/GPU host configuration.
type HostSignature struct {
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	CPUModel       string `json:"cpu_model"`
	CPUCores       int    `json:"cpu_cores"`
	GPUName        string `json:"gpu_name,omitempty"`
	VRAMTotalBytes uint64 `json:"vram_total_bytes,omitempty"`
}

// Matches returns true iff two HostSignatures refer to the same host hardware/OS.
func (h HostSignature) Matches(other HostSignature) bool {
	return h.OS == other.OS &&
		h.Arch == other.Arch &&
		h.CPUModel == other.CPUModel &&
		h.CPUCores == other.CPUCores &&
		h.GPUName == other.GPUName &&
		h.VRAMTotalBytes == other.VRAMTotalBytes
}

// Profile persists ABBA-calibrated auto-routing and CPU multiplication thresholds.
type Profile struct {
	SchemaVersion int           `json:"schema_version"`
	Host          HostSignature `json:"host"`
	CreatedAtUTC  string        `json:"created_at_utc"`
	ExpiresAtUTC  string        `json:"expires_at_utc"`
	AutoCUDAMinN  uint64        `json:"auto_cuda_min_n"`
	Toom3Limbs    int           `json:"toom3_limbs"`
	NTTLimbs24T   int           `json:"ntt_limbs_24t"`
	Calibrated    bool          `json:"calibrated"`
	ABBAResults   []ABBAResult  `json:"abba_results,omitempty"`
}

// DefaultProfile returns baseline normative thresholds bound to host at the current time.
func DefaultProfile(host HostSignature, now time.Time) Profile {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	return Profile{
		SchemaVersion: ProfileSchemaVersion,
		Host:          host,
		CreatedAtUTC:  now.Format(time.RFC3339),
		ExpiresAtUTC:  now.Add(ProfileTTL).Format(time.RFC3339),
		AutoCUDAMinN:  DefaultAutoCUDAMinN,
		Toom3Limbs:    DefaultToom3Limbs,
		NTTLimbs24T:   DefaultNTTLimbs24T,
		Calibrated:    false,
	}
}

// ClampThresholds clamps calibrated thresholds strictly to normative hard bounds.
func ClampThresholds(cudaMinN uint64, toom3Limbs, nttLimbs24T int) (clampedCUDA uint64, clampedToom3, clampedNTT int) {
	clampedCUDA = min(max(cudaMinN, MinAutoCUDAMinN), MaxAutoCUDAMinN)
	clampedToom3 = min(max(toom3Limbs, MinToom3Limbs), MaxToom3Limbs)
	clampedNTT = min(max(nttLimbs24T, MinNTTLimbs24T), MaxNTTLimbs24T)
	return clampedCUDA, clampedToom3, clampedNTT
}

// ValidateProfile checks schema_version, hard bounds, host signature match, and 7-day TTL.
func ValidateProfile(p Profile, host HostSignature, now time.Time) error {
	if p.SchemaVersion != ProfileSchemaVersion {
		return fmt.Errorf("profile schema_version=%d, want %d", p.SchemaVersion, ProfileSchemaVersion)
	}
	if p.AutoCUDAMinN < MinAutoCUDAMinN || p.AutoCUDAMinN > MaxAutoCUDAMinN {
		return fmt.Errorf("auto_cuda_min_n=%d outside [%d, %d]", p.AutoCUDAMinN, MinAutoCUDAMinN, MaxAutoCUDAMinN)
	}
	if p.Toom3Limbs < MinToom3Limbs || p.Toom3Limbs > MaxToom3Limbs {
		return fmt.Errorf("toom3_limbs=%d outside [%d, %d]", p.Toom3Limbs, MinToom3Limbs, MaxToom3Limbs)
	}
	if p.NTTLimbs24T < MinNTTLimbs24T || p.NTTLimbs24T > MaxNTTLimbs24T {
		return fmt.Errorf("ntt_limbs_24t=%d outside [%d, %d]", p.NTTLimbs24T, MinNTTLimbs24T, MaxNTTLimbs24T)
	}
	if !p.Host.Matches(host) {
		return errors.New("profile host signature mismatch")
	}
	createdAt, err := time.Parse(time.RFC3339, p.CreatedAtUTC)
	if err != nil {
		return fmt.Errorf("invalid created_at_utc: %w", err)
	}
	expiresAt, err := time.Parse(time.RFC3339, p.ExpiresAtUTC)
	if err != nil {
		return fmt.Errorf("invalid expires_at_utc: %w", err)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	maxValid := createdAt.Add(ProfileTTL)
	if expiresAt.After(maxValid) {
		expiresAt = maxValid
	}
	if now.After(expiresAt) || now.Before(createdAt.Add(-time.Minute)) {
		return errors.New("profile calibration TTL expired")
	}
	return nil
}

// DefaultProfilePath returns the per-user calibration profile location under os.UserConfigDir().
func DefaultProfilePath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(base, "fibcpugpu", "profile.json"), nil
}

// SaveJSONAtomic writes any JSON-serializable payload atomically using temp file + Sync + Rename.
func SaveJSONAtomic(path string, v any) error {
	cleanPath := filepath.Clean(path)
	dir := filepath.Dir(cleanPath)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create output directory %s: %w", dir, err)
	}

	payload, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal JSON: %w", err)
	}
	payload = append(payload, '\n')

	tmpFile, err := os.CreateTemp(dir, ".fibcpugpu-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file in %s: %w", dir, err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, wErr := tmpFile.Write(payload); wErr != nil {
		return fmt.Errorf("write temp JSON %s: %w", tmpPath, wErr)
	}
	if sErr := tmpFile.Sync(); sErr != nil {
		return fmt.Errorf("fsync temp JSON %s: %w", tmpPath, sErr)
	}
	if cErr := tmpFile.Close(); cErr != nil {
		return fmt.Errorf("close temp JSON %s: %w", tmpPath, cErr)
	}
	_ = os.Chmod(tmpPath, 0o600)
	if rErr := os.Rename(tmpPath, cleanPath); rErr != nil {
		return fmt.Errorf("atomic rename %s -> %s: %w", tmpPath, cleanPath, rErr)
	}
	cleanupTmp = false
	return nil
}

// SaveProfileAtomic validates bounds/schema and writes Profile atomically via temp + Rename.
func SaveProfileAtomic(path string, p Profile) error {
	if err := ValidateProfile(p, p.Host, time.Now().UTC()); err != nil {
		// Allow persisting just-created profiles whose CreatedAtUTC matches now; reject bad schema/bounds.
		if p.SchemaVersion != ProfileSchemaVersion {
			return err
		}
		if p.AutoCUDAMinN < MinAutoCUDAMinN || p.AutoCUDAMinN > MaxAutoCUDAMinN ||
			p.Toom3Limbs < MinToom3Limbs || p.Toom3Limbs > MaxToom3Limbs ||
			p.NTTLimbs24T < MinNTTLimbs24T || p.NTTLimbs24T > MaxNTTLimbs24T {
			return err
		}
		if _, pErr := time.Parse(time.RFC3339, p.CreatedAtUTC); pErr != nil {
			return err
		}
		if _, pErr := time.Parse(time.RFC3339, p.ExpiresAtUTC); pErr != nil {
			return err
		}
	}
	return SaveJSONAtomic(path, p)
}

// LoadProfile reads and validates a saved calibration profile against host and 7-day TTL.
// Missing, expired, or mismatched-host profiles return (Profile{}, false, nil).
func LoadProfile(path string, host HostSignature, now time.Time) (prof Profile, active bool, err error) {
	if path == "" {
		return Profile{}, false, nil
	}
	raw, rErr := os.ReadFile(filepath.Clean(path))
	if rErr != nil {
		if errors.Is(rErr, os.ErrNotExist) {
			return Profile{}, false, nil
		}
		return Profile{}, false, fmt.Errorf("read profile %s: %w", path, rErr)
	}

	var loaded Profile
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dErr := dec.Decode(&loaded); dErr != nil {
		return Profile{}, false, fmt.Errorf("decode profile %s: %w", path, dErr)
	}
	if vErr := ValidateProfile(loaded, host, now); vErr != nil {
		return Profile{}, false, nil
	}
	return loaded, true, nil
}
