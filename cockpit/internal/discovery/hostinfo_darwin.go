//go:build darwin

package discovery

import (
	"bytes"
	"context"
	"io"
	"math"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
)

func probeHostHardware() (cpuModel string, cpuCores int, ramGiB float64) {
	cpuCores = runtime.NumCPU()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if out, err := runFixedSysctl(ctx, "machdep.cpu.brand_string"); err == nil {
		cpuModel = strings.TrimSpace(out)
	}
	if out, err := runFixedSysctl(ctx, "hw.memsize"); err == nil {
		if totalBytes, parseErr := strconv.ParseUint(strings.TrimSpace(out), 10, 64); parseErr == nil && totalBytes > 0 {
			ramGiB = math.Round((float64(totalBytes)/float64(1<<30))*100) / 100
		}
	}
	return cpuModel, cpuCores, ramGiB
}

func runFixedSysctl(ctx context.Context, key string) (string, error) {
	var buf bytes.Buffer
	_, err := proc.RunStreamed(
		ctx,
		proc.CommandSpec{Bin: "sysctl", Args: []string{"-n", key}},
		func(r io.Reader) error {
			_, copyErr := io.Copy(&buf, io.LimitReader(r, 4096))
			return copyErr
		},
		nil,
	)
	return buf.String(), err
}
