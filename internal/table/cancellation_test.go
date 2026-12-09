package table

// cancellation_test.go — pins the ctx cancellation branches in Processor.extract /
// extractTableData: a pre-cancelled context skips the whole extraction, and one that
// fires mid-walk keeps whatever rows were already collected but renders nothing.

import (
	"context"
	"sync"
	"testing"
	"time"
)

// cancelAfterErrsCtx cancels itself after its Err method has been called n times,
// mirroring the read path's cancelAfterCtx but counting the per-node Err probes
// the table walk makes.
type cancelAfterErrsCtx struct {
	mu        sync.Mutex
	remaining int
}

func newCancelAfterErrs(n int) *cancelAfterErrsCtx {
	return &cancelAfterErrsCtx{remaining: n}
}

func (c *cancelAfterErrsCtx) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *cancelAfterErrsCtx) Done() <-chan struct{}       { return nil }

func (c *cancelAfterErrsCtx) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.remaining <= 0 {
		return context.Canceled
	}
	c.remaining--
	return nil
}

func (c *cancelAfterErrsCtx) Value(any) any { return nil }

func TestProcessorExtractPreCancelledContext(t *testing.T) {
	t.Parallel()

	p := NewProcessor(capTestAccessor{}, capTestWalker{})
	tb := NewTrackedBuilder()
	node := parseCapTestTable(t, `<table><tr><td>cell</td></tr></table>`)

	p.Extract(context.Background(), node, tb, "markdown") // sanity: renders something
	if tb.Len() == 0 {
		t.Fatal("sanity: Extract with live context rendered nothing")
	}

	tb.Reset()
	p.Extract(newCancelAfterErrs(0), node, tb, "markdown") // already cancelled
	if tb.Len() != 0 {
		t.Errorf("Extract(pre-cancelled) wrote %d bytes, want none", tb.Len())
	}
}

func TestProcessorExtractCancelledMidWalk(t *testing.T) {
	t.Parallel()

	p := NewProcessor(capTestAccessor{}, capTestWalker{})
	tb := NewTrackedBuilder()
	node := parseCapTestTable(t, `<table><tr><td>a</td></tr><tr><td>b</td></tr><tr><td>c</td></tr></table>`)

	// The walk probes Err once per node; cancelling partway through leaves the rows
	// collected so far (at least the first row, not all three), and the post-walk
	// check must suppress all rendering.
	rows := p.extractTableData(newCancelAfterErrs(4), node, "markdown", nil)
	if len(rows) == 0 || len(rows) == 3 {
		t.Errorf("mid-walk cancel: rows = %d, want a partial collection (1 or 2)", len(rows))
	}

	// Render path with the same mid-walk cancellation: extract writes nothing.
	p.Extract(newCancelAfterErrs(4), node, tb, "markdown")
	if tb.Len() != 0 {
		t.Errorf("Extract(cancelled mid-walk) wrote %d bytes, want none", tb.Len())
	}
}
