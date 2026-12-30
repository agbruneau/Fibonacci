package cli

import "os"

type palette struct {
	primary   string
	secondary string
	success   string
	warning   string
	errColor  string
	info      string
	bold      string
	underline string
	reset     string
}

func noColorRequested() bool {
	_, present := os.LookupEnv("NO_COLOR")
	return present
}

func newPalette(noColor bool) palette {
	if noColor || noColorRequested() {
		return palette{}
	}
	return palette{
		primary:   "\033[38;5;39m",
		secondary: "\033[38;5;245m",
		success:   "\033[38;5;82m",
		warning:   "\033[38;5;220m",
		errColor:  "\033[38;5;196m",
		info:      "\033[38;5;141m",
		bold:      "\033[1m",
		underline: "\033[4m",
		reset:     "\033[0m",
	}
}
