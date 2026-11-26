package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// log.go is the player's whole output surface: three levels, one line per
// event, no JSON.
//
//   - debug: the routing the harness did and the full turn prompt.
//   - info: each turn's plan, the model's read, every action's result, why
//     the clock stopped, and how the run ended.
//   - error: something failed. Goes to stderr, so a healthy run leaves stderr
//     empty while stdout carries the transcript.

type level int

const (
	levelDebug level = iota
	levelInfo
	levelError
)

// logThreshold is the minimum level written. -log-level sets it.
var logThreshold = levelInfo

// parseLevel accepts the flag spelling of a level.
func parseLevel(s string) (level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return levelDebug, nil
	case "info":
		return levelInfo, nil
	case "error":
		return levelError, nil
	}
	return 0, fmt.Errorf("unknown log level %q: use debug, info or error", s)
}

// logAt writes one leveled line, "<time> <LEVEL> <message>".
func logAt(l level, format string, args ...any) {
	if l < logThreshold {
		return
	}
	tag, out := "DEBUG", os.Stdout
	switch l {
	case levelInfo:
		tag = "INFO"
	case levelError:
		tag, out = "ERROR", os.Stderr
	}
	fmt.Fprintf(out, "%s %-5s "+format+"\n",
		append([]any{time.Now().Format("15:04:05"), tag}, args...)...)
}

func debugf(format string, args ...any) { logAt(levelDebug, format, args...) }
func infof(format string, args ...any)  { logAt(levelInfo, format, args...) }
func errorf(format string, args ...any) { logAt(levelError, format, args...) }
