//go:build !windows

package cli

import "time"

type clockStamp struct {
	t time.Time
}

func nowStamp() clockStamp {
	return clockStamp{t: time.Now()}
}

func (s clockStamp) since() time.Duration {
	d := time.Since(s.t)
	if d < 0 {
		return 0
	}
	return d
}
