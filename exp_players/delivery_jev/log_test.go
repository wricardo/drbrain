package main

import (
	"io"
	"os"
	"strings"
	"testing"
)

// captureLog runs fn with the given threshold and returns everything written to
// stdout. The logger writes to os.Stdout through logAt, which is the only place
// a test can intercept it.
func captureLog(t *testing.T, l level, fn func()) string {
	t.Helper()
	oldOut, oldLevel := os.Stdout, logThreshold
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, logThreshold = w, l
	fn()
	logThreshold = oldLevel
	os.Stdout = oldOut
	w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestParseLevel(t *testing.T) {
	for in, want := range map[string]level{"debug": levelDebug, "INFO": levelInfo, " error ": levelError} {
		got, err := parseLevel(in)
		if err != nil || got != want {
			t.Fatalf("parseLevel(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := parseLevel("warn"); err == nil {
		t.Fatal("accepted an unknown level")
	}
}

func TestQuestionOrderPutsScalarsBeforeTakes(t *testing.T) {
	qs := map[string]Question{
		"take_9":     Noul{Instructions: "x"},
		"urgent":     Noul{Instructions: "x"},
		"stance":     Noul{Instructions: "x"},
		"buy_tier":   Noul{Instructions: "x"},
		"take_1":     Noul{Instructions: "x"},
		"zzz_extra":  Noul{Instructions: "x"},
		"fleet_size": Noul{Instructions: "x"}, // not a real key: sorted last
	}
	got := strings.Join(questionOrder(qs, []string{"9", "1"}), ",")
	want := "stance,buy_tier,urgent,take_9,take_1,fleet_size,zzz_extra"
	if got != want {
		t.Fatalf("order = %s, want %s", got, want)
	}
}

// TestInfoPrintsQuestionsAnswersAndDecision pins the contract of the default
// level: what Jev was asked and what it answered is info, the option text is
// debug.
func TestInfoPrintsQuestionsAnswersAndDecision(t *testing.T) {
	qs := map[string]Question{
		"stance": Choice{
			Instructions: "Choose the operating stance.",
			Criteria:     map[string]string{"serve": "the fleet can clear the queue"},
		},
		"take_ord_1": Noul{Instructions: "Should order ord_1 be assigned now?"},
	}
	res := &JevResult{
		Model: "jev-test",
		Answers: map[string]JevAnswer{
			"stance":     ChoiceAnswer{Choice: "serve", Probabilities: map[string]float64{"serve": 0.99}},
			"take_ord_1": NoulAnswer{P: 0.8},
		},
	}

	info := captureLog(t, levelInfo, func() { logQuestions(qs, []string{"ord_1"}, res) })
	for _, want := range []string{
		"INFO  asking jev-test 2 questions",
		"INFO  Q stance: Choose the operating stance.",
		`INFO  A stance: "serve" p=0.990`,
		"INFO  Q take_ord_1: Should order ord_1 be assigned now?",
		"INFO  A take_ord_1: p=0.800",
	} {
		if !strings.Contains(info, want) {
			t.Fatalf("info output missing %q:\n%s", want, info)
		}
	}
	if strings.Contains(info, "option") {
		t.Fatalf("info printed an option line:\n%s", info)
	}

	debug := captureLog(t, levelDebug, func() { logQuestions(qs, []string{"ord_1"}, res) })
	if !strings.Contains(debug, "DEBUG     option serve = the fleet can clear the queue") {
		t.Fatalf("debug output missing the option text:\n%s", debug)
	}
}

func TestUnansweredQuestionIsNotANo(t *testing.T) {
	qs := map[string]Question{"urgent": Noul{Instructions: "Will an order expire?"}}
	out := captureLog(t, levelInfo, func() { logQuestions(qs, nil, &JevResult{Model: "m"}) })
	if want := "A urgent: no answer"; !strings.Contains(out, want) {
		t.Fatalf("output missing %q:\n%s", want, out)
	}
}

func TestErrorLevelAloneIsQuietOnStdout(t *testing.T) {
	out := captureLog(t, levelError, func() {
		debugf("planner detail")
		infof("decision")
	})
	if out != "" {
		t.Fatalf("stdout at error level = %q, want empty", out)
	}
}
