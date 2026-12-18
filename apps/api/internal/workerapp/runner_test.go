package workerapp

import (
	"context"
	"testing"

	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

func TestRunnerNilAndValidation(t *testing.T) {
	// Shutdown on nil Runner must be a safe no-op.
	var r *Runner
	r.Shutdown()

	_, err := Start(context.Background(), platform.Config{}, nil, nil, nil, nil)
	if err == nil {
		t.Fatal("expected error when starting workerapp with empty Config")
	}
}
