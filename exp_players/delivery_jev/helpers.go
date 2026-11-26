package main

import (
	"fmt"
	"sort"
	"strings"
)

// bigEnoughClasses names the unlocked vehicle classes that could carry a
// quantity, so a capacity-blocked order tells Jev what would fix it.
func bigEnoughClasses(s *Snapshot, qty int) string {
	var names []string
	for _, c := range s.CarClasses {
		if c.Unlocked && c.Capacity >= qty {
			names = append(names, fmt.Sprintf("%s ($%.0f)", c.ClassName, c.Price))
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return " (no unlocked class carries that many boxes)"
	}
	return " (a " + strings.Join(names, " or ") + " could carry it)"
}
