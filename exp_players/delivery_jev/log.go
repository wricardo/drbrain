package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// log.go is the player's whole output surface: three levels, one line per
// event, no JSON.
//
//   - debug: everything the planner did — cycle state, actions, refusals,
//     deltas, the state text Jev classifies, and each question's options.
//   - info: the conversation and the verdict — the questions asked to Jev, the
//     answer it gave to each, the resulting decision, and how the run ended.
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

// scalarOrder is the order scalar questions are logged in: the operating
// picture first, then the judgements that follow from it.
var scalarOrder = []string{
	"stance",
	"build", "urgent", "bottleneck", "loss_is_expiry",
}

// questionOrder lists question keys in a stable reading order: the fixed
// scalars, then the take_<id> questions in the order the planner ranked them,
// then anything else alphabetically.
func questionOrder(qs map[string]Question, takes []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(k string) {
		if _, ok := qs[k]; ok && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, k := range scalarOrder {
		add(k)
	}
	var fleets []string
	for k := range qs {
		if strings.HasPrefix(k, "fleet_") {
			fleets = append(fleets, k)
		}
	}
	sort.Strings(fleets)
	for _, k := range fleets {
		add(k)
	}
	for _, id := range takes {
		add("take_" + id)
	}
	var rest []string
	for k := range qs {
		if !seen[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	for _, k := range rest {
		add(k)
	}
	return out
}

// logQuestions prints the questions asked to Jev and the answer to each, at
// info, in reading order. A choice's options are debug: they annotate the
// question rather than being part of it.
func logQuestions(qs map[string]Question, takes []string, res *JevResult) {
	infof("asking %s %d questions", res.Model, len(qs))
	for _, key := range questionOrder(qs, takes) {
		var instructions string
		switch q := qs[key].(type) {
		case Choice:
			instructions = q.Instructions
			opts := make([]string, 0, len(q.Criteria))
			for opt := range q.Criteria {
				opts = append(opts, opt)
			}
			sort.Strings(opts)
			for _, opt := range opts {
				debugf("    option %s = %s", opt, q.Criteria[opt])
			}
		case Noul:
			instructions = q.Instructions
		}
		infof("Q %s: %s", key, instructions)
		infof("A %s: %s", key, answerText(res.Answers[key]))
	}
}

// answerText renders one answer, including the case where Jev sent none: a
// skipped question is not a "no".
func answerText(a JevAnswer) string {
	if a == nil {
		return "no answer (Jev did not answer this question)"
	}
	return a.String()
}
