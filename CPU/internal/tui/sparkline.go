package tui

import "math"

// sparklineChars maps values 0..7 to Unicode block elements ▁▂▃▄▅▆▇█.
var sparklineChars = [8]rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// RenderSparkline converts values (0..100) into a sparkline string using Unicode blocks.
func RenderSparkline(values []float64) string {
	if len(values) == 0 {
		return ""
	}
	runes := make([]rune, len(values))
	for i, v := range values {
		if math.IsNaN(v) || math.IsInf(v, -1) || v < 0 {
			v = 0
		} else if math.IsInf(v, 1) || v > 100 {
			v = 100
		}
		idx := int(v / 100.0 * 7.0)
		if idx < 0 {
			idx = 0
		} else if idx > 7 {
			idx = 7
		}
		runes[i] = sparklineChars[idx]
	}
	return string(runes)
}
