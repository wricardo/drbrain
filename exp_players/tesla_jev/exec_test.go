package main

import "testing"

func TestMayRestart(t *testing.T) {
	for _, tc := range []struct {
		attempts, retries int
		want              bool
	}{
		{0, -1, true},
		{99, -1, true},
		{0, 0, false},
		{0, 1, true},
		{1, 1, false},
		{1, 2, true},
	} {
		if got := mayRestart(tc.attempts, tc.retries); got != tc.want {
			t.Fatalf("mayRestart(%d,%d) = %v, want %v", tc.attempts, tc.retries, got, tc.want)
		}
	}
}
