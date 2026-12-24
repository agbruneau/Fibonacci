// Package adapters wraps CPU/ (fibcalc), GPU/ (fibtitan), and Colab/
// (fibcolab) as strict black-box CLI subprocesses without shell invocation or
// cross-module Go imports.
package adapters

import (
	"bytes"
	"sync"
)

const (
	// MaxLineBytes bounds any single captured stdout/stderr log line (4 KiB).
	MaxLineBytes = 4 * 1024
	// MaxRetainedLogBytes bounds in-memory log retention per target (256 KiB).
	MaxRetainedLogBytes = 256 * 1024
	// MaxJSONOutputBytes bounds structured JSON output read from engine CLIs (4 MiB).
	MaxJSONOutputBytes = 4 << 20
)

// LineCapWriter splits incoming bytes into bounded lines, streams each line via
// onLine, and retains up to MaxRetainedLogBytes in memory.
type LineCapWriter struct {
	mu           sync.Mutex
	maxLine      int
	maxRetained  int
	retainedSize int
	lines        []string
	pending      []byte
	truncatedCur bool
	onLine       func(line string)
}

// NewLineCapWriter creates a bounded line-streaming writer.
func NewLineCapWriter(onLine func(line string)) *LineCapWriter {
	return &LineCapWriter{
		maxLine:     MaxLineBytes,
		maxRetained: MaxRetainedLogBytes,
		lines:       []string{},
		onLine:      onLine,
	}
}

// Write splits p on newlines, capping each line to MaxLineBytes.
func (w *LineCapWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	var emit []string
	for _, b := range p {
		if b == '\n' {
			line := w.finishLineLocked()
			emit = append(emit, line)
			continue
		}
		if b == '\r' {
			continue
		}
		if len(w.pending) < w.maxLine {
			w.pending = append(w.pending, b)
		} else {
			w.truncatedCur = true
		}
	}
	cb := w.onLine
	w.mu.Unlock()

	if cb != nil {
		for _, line := range emit {
			cb(line)
		}
	}
	return len(p), nil
}

// Flush emits any trailing partial line without a newline terminator.
func (w *LineCapWriter) Flush() {
	w.mu.Lock()
	if len(w.pending) == 0 && !w.truncatedCur {
		w.mu.Unlock()
		return
	}
	line := w.finishLineLocked()
	cb := w.onLine
	w.mu.Unlock()
	if cb != nil {
		cb(line)
	}
}

// Lines returns a snapshot copy of retained bounded log lines.
func (w *LineCapWriter) Lines() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]string, len(w.lines))
	copy(out, w.lines)
	return out
}

// Joined returns all retained log lines concatenated with LF.
func (w *LineCapWriter) Joined() string {
	lines := w.Lines()
	var buf bytes.Buffer
	for i, l := range lines {
		if i > 0 {
			buf.WriteByte('\n')
		}
		buf.WriteString(l)
	}
	return buf.String()
}

func (w *LineCapWriter) finishLineLocked() string {
	line := string(w.pending)
	if w.truncatedCur {
		line += "...[truncated]"
	}
	w.pending = w.pending[:0]
	w.truncatedCur = false

	entrySize := len(line) + 1
	if w.retainedSize+entrySize <= w.maxRetained {
		w.lines = append(w.lines, line)
		w.retainedSize += entrySize
	} else if entrySize <= w.maxRetained {
		for len(w.lines) > 0 && w.retainedSize+entrySize > w.maxRetained {
			w.retainedSize -= len(w.lines[0]) + 1
			w.lines = w.lines[1:]
		}
		w.lines = append(w.lines, line)
		w.retainedSize += entrySize
	}
	return line
}
