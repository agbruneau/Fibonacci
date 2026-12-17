package sysinfo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// WorkersInfo reports resolved native worker binaries on this host.
type WorkersInfo struct {
	CPUBin  string `json:"cpu_bin"`
	CPUOK   bool   `json:"cpu_ok"`
	CUDABin string `json:"cuda_bin"`
	CUDAOK  bool   `json:"cuda_ok"`
}

// ResolveWorkers checks candidate paths for fibcpugpu-cpu(.exe) and fibcpugpu-cuda.
func ResolveWorkers(ctx context.Context) WorkersInfo {
	if ctx == nil {
		ctx = context.Background()
	}
	_ = ctx

	cpuName := "fibcpugpu-cpu"
	if runtime.GOOS == "windows" {
		cpuName += ".exe"
	}
	cpuPath, cpuOK := findWorkerBinary(cpuName)
	cudaPath, cudaOK := findWorkerBinary("fibcpugpu-cuda")

	return WorkersInfo{
		CPUBin:  cpuPath,
		CPUOK:   cpuOK,
		CUDABin: cudaPath,
		CUDAOK:  cudaOK,
	}
}

func findWorkerBinary(name string) (string, bool) {
	var dirs []string
	if exe, err := os.Executable(); err == nil && exe != "" {
		dirs = append(dirs, filepath.Dir(exe))
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		dirs = append(dirs,
			filepath.Join(wd, "build"),
			filepath.Join(wd, "..", "build"),
			filepath.Join(wd, "..", "..", "build"),
			wd,
		)
	}
	for _, d := range dirs {
		cand := filepath.Join(d, name)
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand, true
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, true
	}
	return "", false
}

// ToWSLPath translates a host path to its WSL POSIX path using wsl.exe -e wslpath -u (zero shell) on Windows.
func ToWSLPath(ctx context.Context, hostPath string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if hostPath == "" {
		return "", errors.New("empty host path")
	}
	if strings.HasPrefix(hostPath, "/") {
		return filepath.ToSlash(hostPath), nil
	}
	if runtime.GOOS != "windows" {
		if translated, ok := DrivePathToWSL(hostPath); ok {
			return translated, nil
		}
		return filepath.ToSlash(hostPath), nil
	}

	wslBin, err := exec.LookPath("wsl.exe")
	if err == nil {
		pCtx, cancel := context.WithTimeout(ctx, subprocProbeTimeout)
		defer cancel()
		cmd := exec.CommandContext(pCtx, "./wsl.exe", "-e", "wslpath", "-u", hostPath)
		cmd.Path = wslBin
		if out, oErr := cmd.Output(); oErr == nil {
			res := strings.TrimSpace(string(out))
			if res != "" && !strings.ContainsAny(res, "\r\n") {
				return res, nil
			}
		}
	}
	if translated, ok := DrivePathToWSL(hostPath); ok {
		return translated, nil
	}
	return "", fmtPathErr(hostPath)
}

// DrivePathToWSL deterministically translates X:\foo\bar or X:/foo/bar to /mnt/x/foo/bar.
func DrivePathToWSL(winPath string) (string, bool) {
	p := strings.TrimSpace(winPath)
	if len(p) < 2 || p[1] != ':' {
		return "", false
	}
	drive := p[0]
	var lowerDrive byte
	switch {
	case drive >= 'A' && drive <= 'Z':
		lowerDrive = drive + ('a' - 'A')
	case drive >= 'a' && drive <= 'z':
		lowerDrive = drive
	default:
		return "", false
	}
	rest := strings.ReplaceAll(p[2:], `\`, `/`)
	if rest == "" {
		rest = "/"
	} else if !strings.HasPrefix(rest, "/") {
		rest = "/" + rest
	}
	return "/mnt/" + string(lowerDrive) + rest, true
}

func fmtPathErr(p string) error {
	return errors.New("cannot translate path to WSL: " + p)
}
