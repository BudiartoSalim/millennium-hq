package helperanalyzer

import (
	"context"
	"testing"
	"time"

	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// A request waits for its answer no longer than 60 s, nor past what is
// left of its context's deadline, the hook's budget (SR-22d).
func TestRequestLimit(t *testing.T) {
	now := time.Now()
	for _, tt := range []struct {
		name string
		left time.Duration
		want time.Duration
	}{
		{"far deadline", time.Hour, 60 * time.Second},
		{"near deadline", 5 * time.Second, 5 * time.Second},
		{"passed deadline", -time.Second, 0},
	} {
		ctx, cancel := context.WithDeadline(context.Background(), now.Add(tt.left))
		if got := requestLimit(ctx, now); got != tt.want {
			t.Errorf("%s: requestLimit = %s, want %s", tt.name, got, tt.want)
		}
		cancel()
	}
	if got := requestLimit(context.Background(), now); got != 60*time.Second {
		t.Errorf("no deadline: requestLimit = %s, want 60s", got)
	}
}

// The helper is started with the context it was given: once that ended,
// it does not start, and the analysis fails rather than waits.
func TestHelperStartsWithTheGivenContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	a := Python(ctx, repoWith(t, nil), toolpathtest.Trusted())
	defer a.Close()
	if _, err := a.Analyze(t.Context(), "a.py", []byte("x = 1\n")); err == nil {
		t.Fatal("a helper whose context ended analyzed a file")
	}
}
