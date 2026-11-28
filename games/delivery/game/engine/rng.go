package engine

import (
	"strconv"
	"time"
)

// Deterministic randomness.
//
// Order spawning and jitter must be reproducible: a save is (seed, commands),
// and replaying it has to produce the same city. So instead of a stateful RNG
// stream — whose position depends on how many times it was called, and is
// therefore fragile when a code path is added — every random decision is a
// pure function of (seed, tick, a label).
//
// That makes replay exact even if the number of random draws per tick changes
// between versions, as long as the labels are stable.

// hashString is FNV-1a, used to fold labels into the seed.
func hashString(s string) uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	h := uint64(offset64)
	for i := range len(s) {
		h ^= uint64(s[i])
		h *= prime64
	}
	return h
}

// mix combines values with a splitmix-style finalizer so nearby inputs produce
// very different outputs.
func mix(v uint64) uint64 {
	v ^= v >> 30
	v *= 0xbf58476d1ce4e5b9
	v ^= v >> 27
	v *= 0x94d049bb133111eb
	v ^= v >> 31
	return v
}

// Roll returns a deterministic value in [0, n) for (seed, tick, label).
// It returns 0 when n <= 0 so callers need no special case.
func Roll(seed uint64, tick int64, label string, n int) int {
	if n <= 0 {
		return 0
	}
	h := mix(seed ^ mix(uint64(tick)) ^ mix(hashString(label)))
	return int(h % uint64(n))
}

// RollRange returns a deterministic value in [lo, hi] inclusive.
func RollRange(seed uint64, tick int64, label string, lo, hi int) int {
	if hi <= lo {
		return lo
	}
	return lo + Roll(seed, tick, label, hi-lo+1)
}

// Pick returns a deterministic element of choices, or "" when empty.
func Pick(seed uint64, tick int64, label string, choices []string) string {
	if len(choices) == 0 {
		return ""
	}
	return choices[Roll(seed, tick, label, len(choices))]
}

// SeedFromLabel turns a player-supplied seed label into the uint64 every
// deterministic decision derives from.
//
// A seed is a name for a world, not a number: "euaeuaeu" is as legitimate as
// "7", and both must replay exactly. So the label is never parsed and rejected;
// it is mapped. A label that is plain decimal keeps its exact numeric value, so
// every seed written before labels were allowed still produces the same world,
// and "007" means the same run as "7". Anything else is folded with the same
// FNV-1a the RNG already uses for its decision labels.
func SeedFromLabel(label string) uint64 {
	if label != "" && len(label) <= 20 {
		digits := true
		for i := range len(label) {
			if label[i] < '0' || label[i] > '9' {
				digits = false
				break
			}
		}
		if digits {
			if v, err := strconv.ParseUint(label, 10, 64); err == nil {
				return v
			}
		}
	}
	// "seed:" keeps a text label from colliding with the decision labels the
	// engine folds elsewhere.
	return hashString("seed:" + label)
}

// RandomSeedLabel returns an explicit numeric seed label, the form a client
// reads back from a snapshot and can replay verbatim.
func RandomSeedLabel() string {
	return strconv.FormatUint(RandomSeed(), 10)
}

// SeedText renders a numeric seed as the canonical decimal label, which is
// exactly what ParseSeedLabel would derive the same uint64 from.
func SeedText(seed uint64) string {
	return strconv.FormatUint(seed, 10)
}

// RandomSeed returns a seed from a monotonic clock, for callers that want each
// session to differ. Tests and replays pass an explicit seed instead.
func RandomSeed() uint64 {
	return uint64(time.Now().UnixNano())
}
