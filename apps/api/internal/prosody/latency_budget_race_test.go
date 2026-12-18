//go:build race

package prosody_test

import "time"

// Race instrumentation adds 2-5x CPU overhead on shared CI runners.
const arabicLatencyBudget = 15 * time.Millisecond
