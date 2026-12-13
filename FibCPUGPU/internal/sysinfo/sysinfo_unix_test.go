//go:build !windows

package sysinfo

import (
	"context"
	"strings"
	"testing"
)

func TestUnixProbeAndMountParsing(t *testing.T) {
	mem := probeHostMemory()
	if mem.totalBytes == 0 || mem.availableBytes == 0 {
		t.Fatalf("probeHostMemory invalid: %+v", mem)
	}

	vol, err := probeVolumeOS(t.TempDir())
	if err != nil || vol.FreeBytes == 0 || vol.FSType == "" {
		t.Fatalf("probeVolumeOS(TempDir) = (%+v, %v)", vol, err)
	}

	mountsSample := []byte(strings.Join([]string{
		"/dev/sda1 / ext4 rw 0 0",
		"tmpfs /tmp tmpfs rw 0 0",
		"G:\\134 /mnt/g vfat rw 0 0",
		"/dev/sdb1 /mnt/my\\040drive 9p rw 0 0",
		"malformed",
	}, "\n"))

	mp, fs := parseMountsForPath("/mnt/g/data.fibc", mountsSample)
	if mp != "/mnt/g" || fs != "vfat" {
		t.Errorf("parseMountsForPath(/mnt/g/...) = (%q, %q), want (/mnt/g, vfat)", mp, fs)
	}
	mp, fs = parseMountsForPath("/mnt/my drive/out.fibc", mountsSample)
	if mp != "/mnt/my drive" || fs != "9p" {
		t.Errorf("parseMountsForPath(/mnt/my drive/...) = (%q, %q)", mp, fs)
	}
	mp, fs = parseMountsForPath("/var/log/app.log", mountsSample)
	if mp != "/" || fs != "ext4" {
		t.Errorf("parseMountsForPath(/var/log/...) = (%q, %q), want (/, ext4)", mp, fs)
	}
	mp, fs = parseMountsForPath("/unmatched", []byte("tmpfs /other tmpfs rw 0 0\n"))
	if mp != "/" || fs != "" {
		t.Errorf("parseMountsForPath unmatched = (%q, %q)", mp, fs)
	}

	if wsl, avail := probeWSLRuntime(context.Background(), true); !wsl || avail != 0 {
		t.Errorf("probeWSLRuntime(alreadyWSL=true) = (%v, %d)", wsl, avail)
	}
	if got, tErr := ToWSLPath(context.Background(), `C:\Users\dev\out.fibc`); tErr != nil || got != "/mnt/c/Users/dev/out.fibc" {
		t.Errorf("ToWSLPath unix drive = (%q, %v)", got, tErr)
	}
	if mpRoot, _ := findMountForPath("/"); mpRoot == "" {
		t.Error("findMountForPath(/) returned empty mount")
	}
	if pathUnderMount("/mnt/g2", "/mnt/g") {
		t.Error("pathUnderMount(/mnt/g2, /mnt/g) should be false")
	}
	if got, err := probeVolumeOS("/nonexistent_fibcpugpu_dir_xyz/file.fibc"); err != nil || got.FreeBytes == 0 {
		t.Errorf("probeVolumeOS fallback to / failed: (%+v, %v)", got, err)
	}
}
