package main

import (
	"fmt"
	"os"
	"strings"
)

// log.go is the player's output surface: three levels, one line per event.
//   - debug: the prompt sent to the model and the raw plan.
//   - info: the plan's actions and their results, plus the run summary.
//   - error: something failed; written to stderr.

type level int

const (
	levelDebug level = iota
	levelInfo
	levelError
)

var logThreshold = levelInfo

func parseLevel(s string) (level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return levelDebug, nil
	case "info":
		return levelInfo, nil
	case "error":
		return levelError, nil
	}
	return levelInfo, fmt.Errorf("unknown log level %q (debug, info or error)", s)
}

func logAt(l level, format string, args ...any) {
	if l < logThreshold {
		return
	}
	line := fmt.Sprintf(format, args...)
	if l == levelError {
		fmt.Fprintln(os.Stderr, line)
		return
	}
	fmt.Fprintln(os.Stdout, line)
}

func debugf(format string, args ...any) { logAt(levelDebug, format, args...) }
func infof(format string, args ...any)  { logAt(levelInfo, format, args...) }
func errorf(format string, args ...any) { logAt(levelError, format, args...) }

func fatalf(format string, args ...any) {
	errorf(format, args...)
	os.Exit(1)
}
