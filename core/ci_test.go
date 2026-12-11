package core

import (
	"os"
	"testing"
)

// skipTimedOnCI skips a test that waits on g++ or clangd with a time limit:
// GitHub's runners are often too slow for it (a cold bits/stdc++.h build
// alone can take most of a minute), and a release should not fail for
// that. It still runs on a developer's machine.
func skipTimedOnCI(t *testing.T) {
	if os.Getenv("CI") != "" {
		t.Skip("timed against g++ / clangd: not on CI runners")
	}
}
