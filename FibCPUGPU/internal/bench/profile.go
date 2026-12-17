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
	ProfileSchemaVersion   = 1
	ProfileTTLDays         = 7
	ProfileTTL             = ProfileTTLDays * 24 * time.Hour
	DefaultProfileFilename = ".fibcpugpu_calibration.json"

	DefaultAutoCUDAMinN uint64 = 100_000_000
	MinAutoCUDAMinN     uint64 = 10_000_000
	MaxAutoCUDAMinN     uint64 = 500_000_000

	DefaultToom3Limbs = 384
	MinToom3Limbs     = 128
	MaxToom3Limbs     = 2048

	DefaultNTTLimbs24T = 8192
	MinNTTLimbs24T     = 4096
	MaxNTTLimbs24T     = 32768
)

// HostSignature binds a calibrated profile to a specific CPU/GPU host configuration.
type HostSignature struct {
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	CPUModel  string `json:"cpu_model"`
	CPUCores  int    `json:"cpu_cores"`
	GPUName   string `json:"gpu_name,omitempty"`
	VRAMBytes uint64 `json:"vram_bytes,omitempty"`
}

// Matches returns true iff two HostSignatures refer to the same host hardware/OS.
func (h HostSignature) Matches(other HostSignature) bool {
	return h.OS == other.OS &&
		h.Arch == other.Arch &&
		h.CPUModel == other.CPUModel &&
		h.CPUCores == other.CPUCores &&
		h.GPUName == other.GPUName &&
		h.VRAMBytes == other.VRAMBytes
}

// Thresholds stores the calibrated runtime thresholds persisted in ~/.fibcpugpu_calibration.json.
type Thresholds struct {
	AutoCUDAMinN uint64 `json:"auto_cuda_min_n"`
	Toom3Limbs   int    `json:"toom3_limbs"`
	NTTLimbs24T  int    `json:"ntt_limbs_24t"`
}

// Profile persists ABBA-calibrated auto-routing and CPU multiplication thresholds (schema_version=1).
// Stored profile files intentionally omit "command", "calibrate", and "profile_path".
type Profile struct {
	SchemaVersion   int           `json:"schema_version"`
	CalibratedAt    string        `json:"calibrated_at"`
	TTLDays         int           `json:"ttl_days"`
	HostSignature   HostSignature `json:"host_signature"`
	Thresholds      Thresholds    `json:"thresholds"`
	ABBATours       int           `json:"abba_tours"`
	ConfidenceScore float64       `json:"confidence_score"`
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
		CalibratedAt:  now.Format(time.RFC3339),
		TTLDays:       ProfileTTLDays,
		HostSignature: host,
		Thresholds: Thresholds{
			AutoCUDAMinN: DefaultAutoCUDAMinN,
			Toom3Limbs:   DefaultToom3Limbs,
			NTTLimbs24T:  DefaultNTTLimbs24T,
		},
		ABBATours:       ABBARounds,
		ConfidenceScore: 0,
	}
}

// ClampThresholds clamps calibrated thresholds strictly to normative hard bounds.
func ClampThresholds(cudaMinN uint64, toom3Limbs, nttLimbs24T int) (clampedCUDA uint64, clampedToom3, clampedNTT int) {
	clampedCUDA = min(max(cudaMinN, MinAutoCUDAMinN), MaxAutoCUDAMinN)
	clampedToom3 = min(max(toom3Limbs, MinToom3Limbs), MaxToom3Limbs)
	clampedNTT = min(max(nttLimbs24T, MinNTTLimbs24T), MaxNTTLimbs24T)
	return clampedCUDA, clampedToom3, clampedNTT
}

// ValidateThresholds verifies hard normative bounds on calibrated runtime thresholds.
func ValidateThresholds(t Thresholds) error {
	if t.AutoCUDAMinN < MinAutoCUDAMinN || t.AutoCUDAMinN > MaxAutoCUDAMinN {
		return fmt.Errorf("auto_cuda_min_n=%d outside [%d, %d]", t.AutoCUDAMinN, MinAutoCUDAMinN, MaxAutoCUDAMinN)
	}
	if t.Toom3Limbs < MinToom3Limbs || t.Toom3Limbs > MaxToom3Limbs {
		return fmt.Errorf("toom3_limbs=%d outside [%d, %d]", t.Toom3Limbs, MinToom3Limbs, MaxToom3Limbs)
	}
	if t.NTTLimbs24T < MinNTTLimbs24T || t.NTTLimbs24T > MaxNTTLimbs24T {
		return fmt.Errorf("ntt_limbs_24t=%d outside [%d, %d]", t.NTTLimbs24T, MinNTTLimbs24T, MaxNTTLimbs24T)
	}
	return nil
}

// ValidateProfile checks schema_version, hard bounds, host signature match, confidence range, and 7-day TTL.
func ValidateProfile(p Profile, host HostSignature, now time.Time) error {
	if err := validateProfileMetadata(p); err != nil {
		return err
	}
	if !p.HostSignature.Matches(host) {
		return errors.New("profile host signature mismatch")
	}
	return validateProfileTTL(p, now)
}

func validateProfileMetadata(p Profile) error {
	if p.SchemaVersion != ProfileSchemaVersion {
		return fmt.Errorf("profile schema_version=%d, want %d", p.SchemaVersion, ProfileSchemaVersion)
	}
	if err := ValidateThresholds(p.Thresholds); err != nil {
		return err
	}
	if p.TTLDays < 1 || p.TTLDays > ProfileTTLDays {
		return fmt.Errorf("ttl_days=%d outside [1, %d]", p.TTLDays, ProfileTTLDays)
	}
	if p.ABBATours < 1 {
		return fmt.Errorf("abba_tours=%d must be >= 1", p.ABBATours)
	}
	if p.ConfidenceScore < 0 || p.ConfidenceScore > 1 {
		return fmt.Errorf("confidence_score=%v outside [0, 1]", p.ConfidenceScore)
	}
	return nil
}

func validateProfileTTL(p Profile, now time.Time) error {
	calibratedAt, err := time.Parse(time.RFC3339, p.CalibratedAt)
	if err != nil {
		return fmt.Errorf("invalid calibrated_at: %w", err)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	ttlDur := time.Duration(p.TTLDays) * 24 * time.Hour
	if ttlDur > ProfileTTL {
		ttlDur = ProfileTTL
	}
	expiresAt := calibratedAt.Add(ttlDur)
	if now.After(expiresAt) || now.Before(calibratedAt.Add(-time.Minute)) {
		return errors.New("profile calibration TTL expired")
	}
	return nil
}

// DefaultProfilePath returns the normative per-user calibration path ~/.fibcpugpu_calibration.json.
func DefaultProfilePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return filepath.Join(home, DefaultProfileFilename), nil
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
	if chErr := os.Chmod(tmpPath, 0o600); chErr != nil {
		return fmt.Errorf("chmod temp JSON %s: %w", tmpPath, chErr)
	}
	if rErr := os.Rename(tmpPath, cleanPath); rErr != nil {
		return fmt.Errorf("atomic rename %s -> %s: %w", tmpPath, cleanPath, rErr)
	}
	cleanupTmp = false
	return nil
}

// SaveProfileAtomic validates schema/bounds/timestamp and writes Profile atomically via temp + Rename.
func SaveProfileAtomic(path string, p Profile) error {
	if err := ValidateProfile(p, p.HostSignature, time.Now().UTC()); err != nil {
		if mErr := validateProfileMetadata(p); mErr != nil {
			return mErr
		}
		if _, pErr := time.Parse(time.RFC3339, p.CalibratedAt); pErr != nil {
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
