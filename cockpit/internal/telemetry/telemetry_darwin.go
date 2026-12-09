//go:build darwin

package telemetry

import (
	"bytes"
	"context"
	"io"
	"strconv"
	"strings"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
)

type hostSampler struct{}

func newHostSampler() *hostSampler {
	return &hostSampler{}
}

func (h *hostSampler) Sample(ctx context.Context) (HostSample, error) {
	var sample HostSample

	// Total physical memory via sysctl -n hw.memsize (fixed constant args, no CGO).
	var totalBytes uint64
	if out, err := runFixedCommand(ctx, "sysctl", "-n", "hw.memsize"); err == nil {
		if v, parseErr := strconv.ParseUint(strings.TrimSpace(out), 10, 64); parseErr == nil {
			totalBytes = v
			sample.RAMTotalBytes = config.FormatUint64Decimal(v)
		}
	}

	// Approximate used memory from vm_stat.
	if out, err := runFixedCommand(ctx, "vm_stat"); err == nil && totalBytes > 0 {
		pageSize := uint64(4096)
		var freePages, speculativePages uint64
		for _, line := range strings.Split(out, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.Contains(trimmed, "page size of") {
				for _, tok := range strings.Fields(trimmed) {
					if ps, err := strconv.ParseUint(tok, 10, 64); err == nil && ps >= 4096 {
						pageSize = ps
						break
					}
				}
				continue
			}
			k, v, ok := strings.Cut(trimmed, ":")
			if !ok {
				continue
			}
			numStr := strings.TrimSuffix(strings.TrimSpace(v), ".")
			n, err := strconv.ParseUint(numStr, 10, 64)
			if err != nil {
				continue
			}
			switch k {
			case "Pages free":
				freePages = n
			case "Pages speculative":
				speculativePages = n
			}
		}
		avail := (freePages + speculativePages) * pageSize
		var used uint64
		if totalBytes >= avail {
			used = totalBytes - avail
		}
		sample.RAMUsedBytes = config.FormatUint64Decimal(used)
	}

	return sample, nil
}

func runFixedCommand(ctx context.Context, bin string, args ...string) (string, error) {
	var buf bytes.Buffer
	_, err := proc.RunStreamed(
		ctx,
		proc.CommandSpec{Bin: bin, Args: args},
		func(r io.Reader) error {
			_, copyErr := io.Copy(&buf, io.LimitReader(r, 16*1024))
			return copyErr
		},
		nil,
	)
	return buf.String(), err
}
