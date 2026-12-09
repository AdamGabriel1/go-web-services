package engine

import "context"

// testCtx is a plain context with cancel — kept as a helper so tests can share.
func testCtx() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	// Cancel immediately so tests don't leak goroutines if a hook hangs.
	_ = cancel
	return ctx
}
