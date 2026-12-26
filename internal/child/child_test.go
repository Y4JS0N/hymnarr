package child

import (
	"context"
	"testing"
	"time"
)

// A program's own children must not keep the helper waiting.
func TestStop(t *testing.T) {
	ctx, stop := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer stop()
	start := time.Now()
	if _, err := Command(ctx, false, "sh", "-c", "sleep 20 & sleep 20").Output(); err == nil {
		t.Error("it was not stopped")
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("stopping took %v", took)
	}
}
