package telemetry

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
)

// QueryNvidiaSMI invokes nvidia-smi with fixed constant arguments (zero user input)
// and parses the first GPU CSV line.
func QueryNvidiaSMI(ctx context.Context) (GPUSample, error) {
	var buf bytes.Buffer
	_, err := proc.RunStreamed(
		ctx,
		proc.CommandSpec{
			Bin: "nvidia-smi",
			Args: []string{
				"--query-gpu=name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw",
				"--format=csv,noheader,nounits",
			},
		},
		func(r io.Reader) error {
			_, copyErr := io.Copy(&buf, io.LimitReader(r, 8192))
			return copyErr
		},
		nil,
	)
	if err != nil {
		return GPUSample{}, err
	}
	for _, line := range strings.Split(buf.String(), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return ParseNvidiaSMICSV(trimmed)
		}
	}
	return GPUSample{}, fmt.Errorf("telemetry: empty nvidia-smi output")
}

// ParseNvidiaSMICSV parses one CSV line produced by:
// nvidia-smi --query-gpu=name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw --format=csv,noheader,nounits
func ParseNvidiaSMICSV(line string) (GPUSample, error) {
	parts := strings.Split(strings.TrimSpace(line), ",")
	if len(parts) < 6 {
		return GPUSample{}, fmt.Errorf("telemetry: expected 6 CSV columns from nvidia-smi, got %d (%q)", len(parts), line)
	}
	name := strings.TrimSpace(parts[0])
	utilPct, err := parseOptionalFloat(parts[1])
	if err != nil {
		return GPUSample{}, fmt.Errorf("telemetry: invalid gpu utilization %q: %w", parts[1], err)
	}
	vramUsed, err := parseOptionalInt(parts[2])
	if err != nil {
		return GPUSample{}, fmt.Errorf("telemetry: invalid vram used %q: %w", parts[2], err)
	}
	vramTotal, err := parseOptionalInt(parts[3])
	if err != nil {
		return GPUSample{}, fmt.Errorf("telemetry: invalid vram total %q: %w", parts[3], err)
	}
	tempC, err := parseOptionalInt(parts[4])
	if err != nil {
		return GPUSample{}, fmt.Errorf("telemetry: invalid gpu temp %q: %w", parts[4], err)
	}
	powerW, err := parseOptionalFloat(parts[5])
	if err != nil {
		return GPUSample{}, fmt.Errorf("telemetry: invalid gpu power %q: %w", parts[5], err)
	}
	return GPUSample{
		Name:         name,
		UtilPct:      utilPct,
		VRAMUsedMiB:  vramUsed,
		VRAMTotalMiB: vramTotal,
		TempC:        tempC,
		PowerW:       powerW,
	}, nil
}

func parseOptionalFloat(raw string) (float64, error) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.EqualFold(s, "N/A") || strings.EqualFold(s, "[N/A]") {
		return 0, nil
	}
	return strconv.ParseFloat(s, 64)
}

func parseOptionalInt(raw string) (int, error) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.EqualFold(s, "N/A") || strings.EqualFold(s, "[N/A]") {
		return 0, nil
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return int(f), nil
	}
	return strconv.Atoi(s)
}
