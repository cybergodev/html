package html

// processor_internal_test.go — white-box tests for the processor plumbing:
// contentNodeAdapter (processor.go), the pooled-processor path and its
// SEC-003 panic conversion (processor_pool.go), and the batch dispatcher's
// panic/cancel accounting (runBatchWithContext). Merged from the former
// processor_adapter_internal_test.go, processor_pool_internal_test.go, and
// batch_internal_test.go.

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"

	stdxhtml "golang.org/x/net/html"
)

// ============================================================================
// contentNodeAdapter (from processor_adapter_internal_test.go)
// ============================================================================

// TestContentNodeAdapterType drives contentNodeAdapter.Type() through every
// branch of its node-type switch, including the default ("unknown") branch.
func TestContentNodeAdapterType(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		nodeType stdxhtml.NodeType
		want     string
	}{
		{"error node", stdxhtml.ErrorNode, "error"},
		{"text node", stdxhtml.TextNode, "text"},
		{"document node", stdxhtml.DocumentNode, "document"},
		{"element node", stdxhtml.ElementNode, "element"},
		{"comment node", stdxhtml.CommentNode, "comment"},
		{"doctype node", stdxhtml.DoctypeNode, "doctype"},
		{"raw node", stdxhtml.RawNode, "raw"},
		{"unknown node type", stdxhtml.NodeType(99), "unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := contentNodeAdapter{&stdxhtml.Node{Type: tt.nodeType}}
			if got := n.Type(); got != tt.want {
				t.Errorf("Type() = %q, want %q", got, tt.want)
			}
		})
	}

	t.Run("nil node returns empty string", func(t *testing.T) {
		t.Parallel()
		var n contentNodeAdapter
		if got := n.Type(); got != "" {
			t.Errorf("Type() on nil node = %q, want empty", got)
		}
	})
}

// TestContentNodeAdapterNilGuards pins the nil-receiver / nil-child branches of
// every accessor: a nil embedded node must yield zero values, and a node whose
// FirstChild/NextSibling/Parent pointer is nil must yield a nil ContentNode
// (never a non-nil adapter wrapping nil).
func TestContentNodeAdapterNilGuards(t *testing.T) {
	t.Parallel()

	t.Run("nil embedded node", func(t *testing.T) {
		t.Parallel()
		var n contentNodeAdapter
		if got := n.Data(); got != "" {
			t.Errorf("Data() on nil node = %q, want empty", got)
		}
		if got := n.AttrValue("href"); got != "" {
			t.Errorf("AttrValue on nil node = %q, want empty", got)
		}
		if attrs := n.Attrs(); attrs != nil {
			t.Errorf("Attrs() on nil node = %v, want nil", attrs)
		}
		if got := n.FirstChild(); got != nil {
			t.Errorf("FirstChild() on nil node = %v, want nil", got)
		}
		if got := n.NextSibling(); got != nil {
			t.Errorf("NextSibling() on nil node = %v, want nil", got)
		}
		if got := n.Parent(); got != nil {
			t.Errorf("Parent() on nil node = %v, want nil", got)
		}
	})

	t.Run("leaf node yields nil navigation results", func(t *testing.T) {
		t.Parallel()
		// A standalone element node has no parent, child, or sibling.
		n := contentNodeAdapter{&stdxhtml.Node{
			Type: stdxhtml.ElementNode,
			Data: "p",
		}}
		if got := n.FirstChild(); got != nil {
			t.Errorf("FirstChild() = %v, want nil for leaf", got)
		}
		if got := n.NextSibling(); got != nil {
			t.Errorf("NextSibling() = %v, want nil for unlinked node", got)
		}
		if got := n.Parent(); got != nil {
			t.Errorf("Parent() = %v, want nil for unlinked node", got)
		}
	})

	t.Run("linked nodes navigate correctly", func(t *testing.T) {
		t.Parallel()
		// parent -> child (two children: a, b).
		parent := &stdxhtml.Node{Type: stdxhtml.ElementNode, Data: "div"}
		a := &stdxhtml.Node{Type: stdxhtml.ElementNode, Data: "a", Parent: parent}
		b := &stdxhtml.Node{Type: stdxhtml.ElementNode, Data: "b", Parent: parent}
		parent.FirstChild, parent.LastChild = a, b
		a.NextSibling, b.PrevSibling = b, a

		np := contentNodeAdapter{parent}
		first := np.FirstChild()
		if first == nil || first.Data() != "a" {
			t.Errorf("FirstChild() = %v (Data %q), want node 'a'", first, first.Data())
		}
		second := first.NextSibling()
		if second == nil || second.Data() != "b" {
			t.Errorf("NextSibling() = %v (Data %q), want node 'b'", second, second.Data())
		}
		back := second.Parent()
		if back == nil || back.Data() != "div" {
			t.Errorf("Parent() = %v (Data %q), want node 'div'", back, back.Data())
		}
	})

	t.Run("attribute access", func(t *testing.T) {
		t.Parallel()
		n := contentNodeAdapter{&stdxhtml.Node{
			Type: stdxhtml.ElementNode,
			Data: "img",
			Attr: []stdxhtml.Attribute{
				{Key: "src", Val: "a.png"},
				{Key: "alt", Val: "pic"},
			},
		}}
		if got := n.AttrValue("src"); got != "a.png" {
			t.Errorf("AttrValue(src) = %q, want %q", got, "a.png")
		}
		if got := n.AttrValue("missing"); got != "" {
			t.Errorf("AttrValue(missing) = %q, want empty", got)
		}
		attrs := n.Attrs()
		if len(attrs) != 2 || attrs[0].Key != "src" || attrs[0].Value != "a.png" {
			t.Errorf("Attrs() = %+v, want [{src a.png} {alt pic}]", attrs)
		}
	})
}

// ============================================================================
// Pooled processor path (from processor_pool_internal_test.go)
// ============================================================================

// withPanickingPool swaps the global processorPool.New for one that always
// panics, draining any cached processors first so Get() is forced to invoke
// New. The original constructor is restored on cleanup. The test must not run
// in parallel with others while the swap is active, so the returned cleanup is
// deferred by the caller rather than relying on t.Parallel sequencing.
func withPanickingPool(t *testing.T) {
	t.Helper()
	orig := processorPool.New
	processorPool.New = func() any {
		panic("SEC-003: simulated pool invariant panic")
	}
	// sync.Pool drops all cached entries on GC, so this guarantees the next
	// Get() calls the (now-panicking) New rather than returning a warm entry.
	runtime.GC()
	t.Cleanup(func() {
		processorPool.New = orig
		// Drain again so a subsequent Get() rebuilds a valid processor with the
		// restored constructor rather than receiving a poisoned nil.
		runtime.GC()
	})
}

// drainPoolAndRetry calls fn until it reports the panicking-pool outcome.
// Parallel tests that use the package-level functions keep handing warm
// entries back to the shared processorPool, so a Get() issued right after a
// drain can still receive a warm entry and never invoke the swapped,
// panicking New. Draining (runtime.GC drops every cached entry) and retrying
// bounds that interference window instead of letting it flake the suite.
func drainPoolAndRetry(fn func() bool) bool {
	for range 100 {
		runtime.GC()
		if fn() {
			return true
		}
	}
	return false
}

// TestGetPooledProcessorSafe_RecoversPoolNewPanic verifies the helper converts
// a panicking pool.New into ErrInternalPanic, preserving the panic value.
func TestGetPooledProcessorSafe_RecoversPoolNewPanic(t *testing.T) {
	withPanickingPool(t)

	var p *Processor
	var err error
	if !drainPoolAndRetry(func() bool {
		p, err = getPooledProcessorSafe()
		return err != nil
	}) {
		t.Fatal("panicking pool.New never surfaced (warm entries kept winning the race)")
	}
	if p != nil {
		t.Fatalf("expected nil processor on pool panic, got %+v", p)
	}
	if !errors.Is(err, ErrInternalPanic) {
		t.Fatalf("expected ErrInternalPanic, got: %v", err)
	}
	if !strings.Contains(err.Error(), "simulated pool invariant panic") {
		t.Fatalf("error should preserve original panic value, got: %v", err)
	}
}

// TestPackageFunctionsSurvivePoolPanic verifies the end-to-end SEC-003 guarantee
// for package-level entry points: with the pooled processor's constructor
// panicking, every public package-level function returns ErrInternalPanic
// instead of crashing the process. Covers both the single-result path
// (withProcessor) and the batch path (withProcessorBatch).
func TestPackageFunctionsSurvivePoolPanic(t *testing.T) {
	withPanickingPool(t)

	htmlBytes := []byte("<html><body><p>hi</p></body></html>")

	single := func(t *testing.T, fn func() error) {
		t.Helper()
		if !drainPoolAndRetry(func() bool {
			err := fn()
			return errors.Is(err, ErrInternalPanic)
		}) {
			t.Fatal("panicking pool.New never surfaced (warm entries kept winning the race)")
		}
	}

	t.Run("Extract", func(t *testing.T) {
		single(t, func() error { _, err := Extract(htmlBytes); return err })
	})

	t.Run("ExtractText", func(t *testing.T) {
		single(t, func() error { _, err := ExtractText(htmlBytes); return err })
	})

	t.Run("ExtractToMarkdown", func(t *testing.T) {
		single(t, func() error { _, err := ExtractToMarkdown(htmlBytes); return err })
	})

	t.Run("ExtractToJSON", func(t *testing.T) {
		single(t, func() error { _, err := ExtractToJSON(htmlBytes); return err })
	})

	t.Run("ExtractAllLinks", func(t *testing.T) {
		single(t, func() error { _, err := ExtractAllLinks(htmlBytes); return err })
	})

	t.Run("ExtractBatch", func(t *testing.T) {
		if !drainPoolAndRetry(func() bool {
			br := ExtractBatch([][]byte{htmlBytes, htmlBytes})
			if br.Failed != 2 || br.Success != 0 {
				return false
			}
			for _, e := range br.Errors {
				if !errors.Is(e, ErrInternalPanic) {
					return false
				}
			}
			return true
		}) {
			t.Fatal("panicking pool.New never surfaced (warm entries kept winning the race)")
		}
	})
}

// TestGetPooledProcessorTypeFallback covers getPooledProcessor's type-corruption
// fallback branch (processor_pool.go:50, previously uncovered). A wrong type in
// the pool must not crash the caller: Get falls back to building a fresh,
// fully-initialized Processor via New(poolCfg).
func TestGetPooledProcessorTypeFallback(t *testing.T) {
	// Not parallel: this corrupts the shared processorPool, so it must not
	// overlap with other tests (or the package-level convenience functions)
	// that Get from the same pool.
	processorPool.Put("not a processor") //nolint:staticcheck // intentionally wrong type: exercises the corruption path

	p := getPooledProcessor()
	if p == nil {
		t.Fatal("getPooledProcessor returned nil after pool corruption")
	}
	// A fallback Processor must be fully usable, not a half-built struct.
	if _, err := p.Extract([]byte("<html><body><p>hi</p></body></html>")); err != nil {
		t.Fatalf("fallback processor unusable: %v", err)
	}
	_ = p.Close()
}

// TestPutPooledProcessorGuards covers putPooledProcessor's degenerate inputs:
// nil is a no-op, and a Processor that was closed during its use is discarded
// rather than resurrected (its cache sweeper is stopped and its audit sink
// closed — handing it back out would violate Close's no-reuse contract).
func TestPutPooledProcessorGuards(t *testing.T) {
	t.Parallel()

	putPooledProcessor(nil) // documented no-op; must not panic

	// A closed processor must be dropped by the discard branch.
	p, err := New(DefaultConfig())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := p.Extract([]byte("<html><body><p>hi</p></body></html>")); err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	putPooledProcessor(p) // closed: discarded, never reused

	// A live processor takes the normal reset-and-return path.
	p2, err := New(DefaultConfig())
	if err != nil {
		t.Fatalf("New(2): %v", err)
	}
	if _, err := p2.Extract([]byte("<html><body><p>hi</p></body></html>")); err != nil {
		t.Fatalf("Extract(2): %v", err)
	}
	putPooledProcessor(p2)
	if got := p2.GetStatistics().TotalProcessed; got != 0 {
		t.Errorf("returned processor kept statistics: TotalProcessed=%d, want 0 after reset", got)
	}
}

// ============================================================================
// Batch dispatcher internals (from batch_internal_test.go)
// ============================================================================

// TestUniformErrorBatch covers the unexported uniformErrorBatch helper directly.
// It is the only constructor path for an all-items-failed BatchResult, so the
// index-correspondence and counter invariants are worth pinning down at the unit
// level (batch_test.go is an external test package and cannot reach it).
func TestUniformErrorBatch(t *testing.T) {
	t.Parallel()

	sentinel := errors.New("batch setup failed")

	tests := []struct {
		name string
		n    int
		err  error
	}{
		{"zero items", 0, sentinel},
		{"single item", 1, sentinel},
		{"three items", 3, sentinel},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			br := uniformErrorBatch(tt.n, tt.err)
			if br == nil {
				t.Fatal("uniformErrorBatch returned nil")
			}
			if len(br.Results) != tt.n {
				t.Errorf("len(Results) = %d, want %d", len(br.Results), tt.n)
			}
			if len(br.Errors) != tt.n {
				t.Errorf("len(Errors) = %d, want %d", len(br.Errors), tt.n)
			}
			if br.Failed != tt.n {
				t.Errorf("Failed = %d, want %d", br.Failed, tt.n)
			}
			if br.Success != 0 {
				t.Errorf("Success = %d, want 0", br.Success)
			}
			if br.Cancelled != 0 {
				t.Errorf("Cancelled = %d, want 0", br.Cancelled)
			}
			for i, e := range br.Errors {
				if !errors.Is(e, tt.err) {
					t.Errorf("Errors[%d] = %v, want %v", i, e, tt.err)
				}
			}
		})
	}
}

// TestRunBatchWithContextWorkerPanic drives the per-worker recover branch of
// runBatchWithContext directly: a panicking extractor must surface as
// ErrInternalPanic for its item only, while the sibling item still succeeds.
func TestRunBatchWithContextWorkerPanic(t *testing.T) {
	t.Parallel()

	p, err := New(DefaultConfig())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = p.Close() }()

	ok := func() (*Result, error) { return &Result{Text: "fine"}, nil }
	boom := func() (*Result, error) { panic("worker exploded") }

	br := p.runBatchWithContext(context.Background(), []extractFunc{ok, boom, ok})
	if br.Success != 2 || br.Failed != 1 || br.Cancelled != 0 {
		t.Fatalf("Success=%d Failed=%d Cancelled=%d, want 2/1/0", br.Success, br.Failed, br.Cancelled)
	}
	if !errors.Is(br.Errors[1], ErrInternalPanic) {
		t.Errorf("Errors[1] = %v, want ErrInternalPanic identity", br.Errors[1])
	}
	if br.Errors[0] != nil || br.Errors[2] != nil {
		t.Errorf("sibling items received errors from the panicking worker: %v / %v", br.Errors[0], br.Errors[2])
	}
	if br.Results[0] == nil || br.Results[0].Text != "fine" {
		t.Errorf("sibling results lost: %+v", br.Results)
	}
}

// TestRunBatchWithContextCallerPanicBackstop covers the caller-goroutine
// recover: a nil Processor panics in the preamble (p.config dereference), and
// runBatchWithContext must fold it into a uniform ErrInternalPanic batch
// rather than letting the panic escape.
func TestRunBatchWithContextCallerPanicBackstop(t *testing.T) {
	t.Parallel()

	var p *Processor
	br := p.runBatchWithContext(context.Background(), []extractFunc{
		func() (*Result, error) { return nil, nil },
	})
	if br == nil {
		t.Fatal("runBatchWithContext returned nil batch")
	}
	if br.Failed != 1 || br.Success != 0 {
		t.Fatalf("Failed=%d Success=%d, want 1/0", br.Failed, br.Success)
	}
	if !errors.Is(br.Errors[0], ErrInternalPanic) {
		t.Errorf("Errors[0] = %v, want ErrInternalPanic identity", br.Errors[0])
	}
}

// TestRecoverPanicWrapsAsErrInternalPanic drives the generic recover wrapper
// directly: the SEC-003 suite injects panicking hooks through public entry
// points, and the batch path above exercises its own per-item recover — this
// pins the wrap contract (ErrInternalPanic identity, panic payload preserved
// in the message, zero value returned) and the untouched normal path.
func TestRecoverPanicWrapsAsErrInternalPanic(t *testing.T) {
	t.Parallel()

	got, err := recoverPanic(func() (string, error) { panic("boom") })
	if got != "" {
		t.Errorf("zero value expected on panic, got %q", got)
	}
	if !errors.Is(err, ErrInternalPanic) {
		t.Fatalf("error = %v, want ErrInternalPanic identity", err)
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Errorf("error message lost the panic payload: %v", err)
	}

	v, err := recoverPanic(func() (string, error) { return "ok", ErrProcessorClosed })
	if v != "ok" || !errors.Is(err, ErrProcessorClosed) {
		t.Errorf("normal path = (%q, %v), want (%q, ErrProcessorClosed)", v, err, "ok")
	}
}

// ---------------------------------------------------------------------------
// Mid-batch cancellation accounting ([FIX-001] boundary additions)
// ---------------------------------------------------------------------------

// TestRunBatchWithContextCancelMidBatch cancels the context while the single
// configured worker is blocked inside an extractor, so the queued item is
// stopped by one of the dispatch-stage cancellation checks (before or while
// acquiring the worker semaphore). Whichever branch takes it, the accounting
// invariant must hold: Success+Failed+Cancelled equals the item count and no
// result slot is both filled and errored.
func TestRunBatchWithContextCancelMidBatch(t *testing.T) {
	t.Parallel()

	cfg := DefaultConfig()
	cfg.WorkerPoolSize = 1
	cfg.MaxCacheEntries = 0
	p, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan *BatchResult, 1)

	go func() {
		done <- p.runBatchWithContext(ctx, []extractFunc{
			func() (*Result, error) {
				close(started)
				<-release
				return &Result{Title: "first"}, nil
			},
			func() (*Result, error) {
				return &Result{Title: "second"}, nil
			},
		})
	}()

	<-started // worker 0 now holds the semaphore inside its extractor
	cancel()  // queued item now hits a dispatch-stage cancellation check
	close(release)

	br := <-done

	if got := br.Success + br.Failed + br.Cancelled; got != 2 {
		t.Errorf("Success+Failed+Cancelled = %d, want 2 (accounting must cover every item)", got)
	}
	if br.Success == 0 || br.Results[0] == nil {
		t.Errorf("blocked item's result lost: %+v", br)
	}
	for i, r := range br.Results {
		if r != nil && br.Errors[i] != nil {
			t.Errorf("item %d has both a result and an error", i)
		}
	}
}

// ============================================================================
// Pool Invariant & Hand-Built Processor Boundaries
// ============================================================================

// TestPoolNewPanicConvertedToError drives the library-invariant panic path in
// the processor pool: poolCfg is valid by construction, so the only way
// processorPool.New's New(poolCfg) fails is an invalid poolCfg — reachable
// here only by mutating the package variable. getPooledProcessorSafe must
// convert the resulting panic into ErrInternalPanic (SEC-003), never let it
// escape the public API. Not parallel: it poisons shared package state and
// restores it via cleanup.
func TestPoolNewPanicConvertedToError(t *testing.T) {
	origCfg := poolCfg
	t.Cleanup(func() { poolCfg = origCfg })
	poolCfg = func() Config {
		c := DefaultConfig()
		c.MaxInputSize = -1 // rejected by Config.Validate
		return c
	}()

	_, err := Extract([]byte("<p>poisoned pool config</p>"))
	if !errors.Is(err, ErrInternalPanic) {
		t.Fatalf("poisoned poolCfg: err = %v, want ErrInternalPanic", err)
	}
}

// TestPoolCorruptionFallbackPanicConvertedToError drives the type-corruption
// fallback path: a foreign value smuggled into processorPool makes Get return
// a non-*Processor, so getPooledProcessor falls back to New(poolCfg); with a
// poisoned poolCfg that fallback panics and must be converted to
// ErrInternalPanic by getPooledProcessorSafe. Not parallel: it poisons shared
// package state and restores it via cleanup (cleanup order matters — cleanups
// run LIFO, so the drain registered first runs LAST, after poolCfg is
// restored).
func TestPoolCorruptionFallbackPanicConvertedToError(t *testing.T) {
	origCfg := poolCfg
	poolCfg = func() Config {
		c := DefaultConfig()
		c.MaxInputSize = -1
		return c
	}()

	t.Cleanup(func() {
		// Drain the injected foreign value so later package-level calls get
		// real processors. Runs after the restore cleanup below.
		_ = processorPool.Get()
	})
	t.Cleanup(func() { poolCfg = origCfg })
	processorPool.Put("not-a-processor") //nolint:staticcheck // SA6002: deliberate foreign-type Put exercising the pool-corruption fallback

	_, err := Extract([]byte("<p>corrupted pool</p>"))
	if !errors.Is(err, ErrInternalPanic) {
		t.Fatalf("corrupted pool: err = %v, want ErrInternalPanic", err)
	}
}

// TestHandBuiltProcessorBoundary pins the zero-value Processor contract: a
// hand-built &Processor{} (bypassing New) must not panic the read-only
// accessors — GetStatistics reports zero statistics, GetAuditLog reports no
// entries — and an extraction attempt surfaces ErrInternalPanic via the
// recoverPanic wrapper rather than crashing.
func TestHandBuiltProcessorBoundary(t *testing.T) {
	p := &Processor{}

	if stats := p.GetStatistics(); stats.TotalProcessed != 0 {
		t.Errorf("hand-built GetStatistics = %+v, want zero", stats)
	}
	if entries := p.GetAuditLog(); len(entries) != 0 {
		t.Errorf("hand-built GetAuditLog = %v, want empty", entries)
	}
	if _, err := p.Extract([]byte("<p>hand-built</p>")); !errors.Is(err, ErrInternalPanic) {
		t.Fatalf("hand-built Extract: err = %v, want ErrInternalPanic", err)
	}
}

// ============================================================================
// scorerAdapter delegation (moved from audit_sink_test.go)
// ============================================================================

// removingScorer is a test scorer that tracks whether ShouldRemove is called.
type removingScorer struct {
	shouldRemoveCalled *bool
}

func (s *removingScorer) Score(node ContentNode) int {
	return 100
}

func (s *removingScorer) ShouldRemove(node ContentNode) bool {
	*s.shouldRemoveCalled = true
	switch node.Type() {
	case "element":
		data := node.Data()
		if data == "nav" || data == "footer" || data == "header" || data == "aside" {
			return true
		}
	}
	return false
}

// TestScorerAdapterDirect table-drives scorerAdapter.Score and ShouldRemove
// across delegation and their nil-guard branches. The internal scoring
// pipeline calls ShouldRemove on DefaultScorer, so the adapter's ShouldRemove
// is only reached through direct invocation or a custom scoring integration.
func TestScorerAdapterDirect(t *testing.T) {
	t.Parallel()

	// externalScorer builds the adapter's external scorer; the called flag is
	// set by removingScorer.ShouldRemove so the delegation rows can prove the
	// external method ran (Score never sets it).
	tests := []struct {
		name           string
		method         string // "Score" or "ShouldRemove"
		externalScorer func(called *bool) Scorer
		node           *stdxhtml.Node
		want           any // int for Score rows, bool for ShouldRemove rows
		wantCalled     bool
	}{
		{
			name:           "Score delegates to external scorer",
			method:         "Score",
			externalScorer: func(*bool) Scorer { return &removingScorer{} },
			node:           &stdxhtml.Node{Type: stdxhtml.ElementNode, Data: "div"},
			want:           100,
		},
		{
			name:   "Score nil external returns 0",
			method: "Score",
			node:   &stdxhtml.Node{Type: stdxhtml.ElementNode},
			want:   0,
		},
		{
			name:           "Score nil node returns 0",
			method:         "Score",
			externalScorer: func(*bool) Scorer { return &removingScorer{} },
			want:           0,
		},
		{
			name:           "ShouldRemove delegates to external scorer",
			method:         "ShouldRemove",
			externalScorer: func(called *bool) Scorer { return &removingScorer{shouldRemoveCalled: called} },
			node:           &stdxhtml.Node{Type: stdxhtml.ElementNode, Data: "nav"},
			want:           true,
			wantCalled:     true,
		},
		{
			name:   "ShouldRemove nil external returns false",
			method: "ShouldRemove",
			node:   &stdxhtml.Node{Type: stdxhtml.ElementNode},
			want:   false,
		},
		{
			name:           "ShouldRemove nil node returns false",
			method:         "ShouldRemove",
			externalScorer: func(*bool) Scorer { return &removingScorer{} },
			want:           false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var externalCalled bool
			s := &scorerAdapter{}
			if tt.externalScorer != nil {
				s.external = tt.externalScorer(&externalCalled)
			}

			var got any
			switch tt.method {
			case "Score":
				got = s.Score(tt.node)
			case "ShouldRemove":
				got = s.ShouldRemove(tt.node)
			default:
				t.Fatalf("unknown method %q", tt.method)
			}
			if got != tt.want {
				t.Errorf("%s() = %v, want %v", tt.method, got, tt.want)
			}
			if externalCalled != tt.wantCalled {
				t.Errorf("external ShouldRemove called = %v, want %v", externalCalled, tt.wantCalled)
			}
		})
	}
}

// ============================================================================
// detectEncoding error path (moved from audit_sink_test.go, made
// deterministic): a forced unknown charset plus non-ASCII bytes reliably
// fails the conversion; pure-ASCII input bypasses the decoder and succeeds.
// ============================================================================

// TestDetectEncodingForcedInvalidCharset pins the error branch of
// detectEncoding through the public Extract path: the wrapped conversion
// error surfaces from Extract, an audit-enabled processor records an
// AuditEventEncodingIssue entry, and ASCII-only input takes the fast path
// that never consults the forced decoder.
func TestDetectEncodingForcedInvalidCharset(t *testing.T) {
	t.Parallel()

	newProc := func(t *testing.T, audit bool) *Processor {
		t.Helper()
		cfg := DefaultConfig()
		cfg.Encoding = "invalid-encoding-xyz"
		if audit {
			cfg.Audit = AuditConfig{Enabled: true, LogEncodingIssues: true}
		}
		p, err := New(cfg)
		if err != nil {
			t.Fatalf("New() failed: %v", err)
		}
		t.Cleanup(func() { _ = p.Close() })
		return p
	}

	nonASCII := []byte("<html><body>\xff\xfe\x00\x01</body></html>")

	t.Run("conversion error surfaces from Extract", func(t *testing.T) {
		t.Parallel()
		p := newProc(t, false)
		_, err := p.Extract(nonASCII)
		if err == nil {
			t.Fatal("Extract with a forced unknown charset and non-ASCII bytes = nil error")
		}
		if !strings.Contains(err.Error(), "encoding detection failed") {
			t.Errorf("Extract error = %v, want the wrapped encoding detection failure", err)
		}
	})

	t.Run("audit records the encoding issue", func(t *testing.T) {
		t.Parallel()
		p := newProc(t, true)
		if _, err := p.Extract(nonASCII); err == nil {
			t.Fatal("expected an error for non-ASCII input under the forced charset")
		}
		for _, e := range p.GetAuditLog() {
			if e.EventType == AuditEventEncodingIssue {
				return // found
			}
		}
		t.Error("no AuditEventEncodingIssue recorded on the detectEncoding error path")
	})

	t.Run("ASCII-only input bypasses the forced decoder", func(t *testing.T) {
		t.Parallel()
		p := newProc(t, false)
		if _, err := p.Extract([]byte("<html><body><p>ascii only</p></body></html>")); err != nil {
			t.Errorf("ASCII-only Extract under a forced unknown charset = %v, want nil", err)
		}
	})
}
