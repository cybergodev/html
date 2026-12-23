package html

// audit_sink_internal_test.go — tests for the built-in AuditSink implementations
// (logger, writer, channel, multi, filtered, level-filtered) and the
// auditCollector record/retention contract, including the D-002 P2
// audit-hardening regressions: field caps on Record, the MaxRawValueLength
// zero-fallback, its Validate rejection, and Close error propagation.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/cybergodev/html/internal"
)

// ---------------------------------------------------------------------------
// LoggerAuditSink
// ---------------------------------------------------------------------------

// TestLoggerAuditSinkWithWriter covers NewLoggerAuditSinkWithWriter and the
// Write/Close round-trip on a logger backed by a custom writer.
func TestLoggerAuditSinkWithWriter(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	sink := NewLoggerAuditSinkWithWriter(&buf)
	if sink == nil {
		t.Fatal("NewLoggerAuditSinkWithWriter returned nil")
	}

	sink.Write(AuditEntry{
		EventType: AuditEventBlockedTag,
		Message:   "blocked <script>",
	})

	output := buf.String()
	// JSON serialization escapes < and > as < / >, so check for
	// the non-escaped portions instead.
	if !strings.Contains(output, "blocked") || !strings.Contains(output, "script") {
		t.Errorf("logger output should contain the message, got: %s", output)
	}

	if err := sink.Close(); err != nil {
		t.Errorf("Close() returned error: %v", err)
	}
}

// ---------------------------------------------------------------------------
// ChannelAuditSink — DroppedCount
// ---------------------------------------------------------------------------

// TestChannelAuditSinkDroppedCount covers DroppedCount (0%). With a zero-capacity
// channel and no consumer, every Write after the buffer fills is dropped and
// counted.
func TestChannelAuditSinkDroppedCount(t *testing.T) {
	t.Parallel()

	sink := NewChannelAuditSink(1) // buffer of 1
	defer func() { _ = sink.Close() }()

	// First Write fills the buffer; subsequent Writes are dropped.
	sink.Write(AuditEntry{EventType: AuditEventBlockedTag, Message: "0"})
	for i := 1; i <= 10; i++ {
		sink.Write(AuditEntry{EventType: AuditEventBlockedTag, Message: "dropped"})
	}

	if got := sink.DroppedCount(); got != 10 {
		t.Errorf("DroppedCount() = %d, want 10", got)
	}
}

// ---------------------------------------------------------------------------
// FilteredSink
// ---------------------------------------------------------------------------

// recordingSink captures entries for assertion.
type recordingSink struct {
	mu      sync.Mutex
	entries []AuditEntry
}

func (r *recordingSink) Write(e AuditEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries = append(r.entries, e)
}

func (r *recordingSink) Close() error { return nil }

func (r *recordingSink) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.entries)
}

// TestFilteredSink covers NewFilteredSink, FilteredSink.Write (both filter-pass
// and filter-reject branches), and FilteredSink.Close.
func TestFilteredSink(t *testing.T) {
	t.Parallel()

	t.Run("filter passes matching entries", func(t *testing.T) {
		t.Parallel()

		rec := &recordingSink{}
		sink := NewFilteredSink(rec, func(e AuditEntry) bool {
			return e.Level == AuditLevelCritical
		})

		sink.Write(AuditEntry{Level: AuditLevelCritical, EventType: AuditEventBlockedTag})
		sink.Write(AuditEntry{Level: AuditLevelInfo, EventType: AuditEventBlockedAttr})
		sink.Write(AuditEntry{Level: AuditLevelCritical, EventType: AuditEventBlockedURL})

		if got := rec.count(); got != 2 {
			t.Errorf("expected 2 entries (critical only), got %d", got)
		}

		if err := sink.Close(); err != nil {
			t.Errorf("Close() = %v", err)
		}
	})

	t.Run("nil filter passes everything", func(t *testing.T) {
		t.Parallel()

		rec := &recordingSink{}
		sink := NewFilteredSink(rec, nil)

		sink.Write(AuditEntry{Level: AuditLevelInfo, EventType: AuditEventBlockedTag})
		sink.Write(AuditEntry{Level: AuditLevelCritical, EventType: AuditEventBlockedURL})

		if got := rec.count(); got != 2 {
			t.Errorf("nil filter should pass everything, got %d", got)
		}
	})
}

// ---------------------------------------------------------------------------
// LevelFilteredSink
// ---------------------------------------------------------------------------

// TestLevelFilteredSink covers NewLevelFilteredSink, Write (pass and reject
// branches), Close, and the internal meetsLevel comparison.
func TestLevelFilteredSink(t *testing.T) {
	t.Parallel()

	// Table-driven: for minLevel = Warning, only Warning and Critical entries
	// should reach the underlying sink.
	tests := []struct {
		name     string
		minLevel AuditLevel
		entries  []AuditLevel
		wantPass int
	}{
		{"min=Info passes all", AuditLevelInfo,
			[]AuditLevel{AuditLevelInfo, AuditLevelWarning, AuditLevelCritical}, 3},
		{"min=Warning filters Info", AuditLevelWarning,
			[]AuditLevel{AuditLevelInfo, AuditLevelWarning, AuditLevelCritical}, 2},
		{"min=Critical filters below", AuditLevelCritical,
			[]AuditLevel{AuditLevelInfo, AuditLevelWarning, AuditLevelCritical}, 1},
		// The threshold is case-insensitively normalized (row folded in from
		// minor_fixes_regression_test.go's TestLevelFilteredSinkNormalizesCase).
		{"capitalized minLevel still normalizes", "Critical",
			[]AuditLevel{AuditLevelInfo, AuditLevelCritical}, 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rec := &recordingSink{}
			sink := NewLevelFilteredSink(rec, tt.minLevel)

			for _, lvl := range tt.entries {
				sink.Write(AuditEntry{Level: lvl, EventType: AuditEventBlockedTag})
			}

			if got := rec.count(); got != tt.wantPass {
				t.Errorf("got %d entries, want %d", got, tt.wantPass)
			}

			if err := sink.Close(); err != nil {
				t.Errorf("Close() = %v", err)
			}
		})
	}
}

// TestWriterAuditSinkWriteMarshalsEntry covers the happy path: a fully
// serializable entry is marshaled and written as one JSON line. The marshal-
// FAILURE branch is pinned separately by TestWriterAuditSinkMarshalError, and
// the underlying-writer failure branch by TestWriterAuditSinkWriteIOError.
func TestWriterAuditSinkWriteMarshalsEntry(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	sink := NewWriterAuditSink(&buf)
	defer func() { _ = sink.Close() }()

	sink.Write(AuditEntry{
		EventType: AuditEventBlockedTag,
		Level:     AuditLevelCritical,
		Message:   "test",
		Timestamp: time.Now(),
	})
	if buf.Len() == 0 {
		t.Error("expected non-empty output after Write")
	}
}

// errWriter returns an error from every Write, exercising the write-failure
// branch of WriterAuditSink.Write (the `s.writer.Write(data)` error path logs
// and drops the entry rather than swallowing the delivery failure).
type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

// TestWriterAuditSinkWriteIOError covers the underlying-writer failure branch:
// a writer whose Write returns an error must not panic, and must drop the entry.
func TestWriterAuditSinkWriteIOError(t *testing.T) {
	t.Parallel()

	sink := NewWriterAuditSink(errWriter{})
	defer func() { _ = sink.Close() }()

	sink.Write(AuditEntry{EventType: AuditEventBlockedTag, Message: "x"}) // must not panic
}

// closeErrSink is a sink whose Close returns a fixed error, for the
// MultiSink.Close aggregation branch.
type closeErrSink struct{ err error }

func (c *closeErrSink) Write(AuditEntry) {}
func (c *closeErrSink) Close() error     { return c.err }

// TestMultiSinkCloseAggregatesErrors covers MultiSink.Close's errors.Join path:
// a sink that fails to close must surface its error instead of being dropped.
func TestMultiSinkCloseAggregatesErrors(t *testing.T) {
	t.Parallel()

	boom := errors.New("sink close failed")
	multi := NewMultiSink(
		&closeErrSink{err: boom},
		&closeErrSink{}, // closes cleanly
	)
	if err := multi.Close(); !errors.Is(err, boom) {
		t.Fatalf("MultiSink.Close() = %v, want it to wrap %v", err, boom)
	}

	// Nil receiver and a nil inner sink are both safe no-ops.
	var nilMulti *MultiSink
	if err := nilMulti.Close(); err != nil {
		t.Errorf("(*MultiSink)(nil).Close() = %v, want nil", err)
	}
	empty := NewMultiSink(nil)
	if err := empty.Close(); err != nil {
		t.Errorf("MultiSink with a nil inner sink = %v, want nil", err)
	}
}

// ---------------------------------------------------------------------------
// MultiSink
// ---------------------------------------------------------------------------

// panickingWriteSink is a MultiSink child whose Write always panics; its
// Close still succeeds so Close-focused tests can reuse it if they want.
type panickingWriteSink struct{}

func (panickingWriteSink) Write(AuditEntry) { panic("boom") }
func (panickingWriteSink) Close() error     { return nil }

// TestMultiSinkWriteIsolatesPanickingChild pins the per-child panic isolation
// of MultiSink.Write.
func TestMultiSinkWriteIsolatesPanickingChild(t *testing.T) {
	t.Parallel()

	// One panicking child must not starve the sinks after it of the entry:
	// fan-out delivery is per-child panic-isolated, so the recording sink
	// still receives what the panicking one aborted mid-loop.
	rec := &recordingSink{}
	multi := NewMultiSink(panickingWriteSink{}, rec)
	multi.Write(AuditEntry{Message: "m"}) // must not panic
	if rec.count() != 1 {
		t.Fatalf("entry not delivered past the panicking child: count=%d", rec.count())
	}
}

// ---------------------------------------------------------------------------
// AuditCollector — integration: RecordBlockedTag/Attr/URL via sanitization
// ---------------------------------------------------------------------------

// TestAuditRecorderExtractionLifecycle merges the former
// TestAuditRecorderViaExtraction and TestProcessorAuditMethodsWithAuditEnabled:
// the *auditCollector recorder methods (RecordBlockedTag/Attr/URL) are exercised
// end-to-end — extraction with audit enabled on dangerous HTML feeds the
// sanitizer → adapter → collector → GetAuditLog path — and ClearAuditLog
// round-trips the log back to empty. GetAuditLog on a processor built WITHOUT
// audit is pinned too: New always installs a collector, so the documented
// contract is an empty NON-nil slice (use the entry count, not a nil check,
// to distinguish the two).
func TestAuditRecorderExtractionLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("audit enabled records blocked tags", func(t *testing.T) {
		t.Parallel()

		cfg := DefaultConfig()
		cfg.Audit = AuditConfig{
			Enabled:           true,
			LogBlockedTags:    true,
			LogBlockedAttrs:   true,
			LogBlockedURLs:    true,
			IncludeRawValues:  true,
			MaxRawValueLength: 200,
		}

		p, err := New(cfg)
		if err != nil {
			t.Fatalf("New() failed: %v", err)
		}
		defer func() { _ = p.Close() }()

		// HTML with dangerous content that triggers sanitization audit events.
		dangerousHTML := []byte(`<html><body>
			<script>alert('xss')</script>
			<div onclick="evil()">content</div>
			<a href="javascript:alert(1)">click</a>
			<p>Safe content</p>
		</body></html>`)

		_, _ = p.Extract(dangerousHTML)

		entries := p.GetAuditLog()

		// At least one entry must have been recorded through the adapter.
		if len(entries) == 0 {
			t.Fatal("expected audit entries from sanitization, got 0")
		}

		// Verify at least one blocked-tag event (script).
		hasBlockedTag := false
		for _, e := range entries {
			if e.EventType == AuditEventBlockedTag {
				hasBlockedTag = true
				break
			}
		}
		if !hasBlockedTag {
			t.Error("expected at least one blocked_tag event from <script> removal")
		}

		// ClearAuditLog round-trips the log back to empty.
		p.ClearAuditLog()
		if got := p.GetAuditLog(); len(got) != 0 {
			t.Errorf("expected 0 entries after ClearAuditLog, got %d", len(got))
		}
	})

	t.Run("GetAuditLog without audit enabled is empty non-nil", func(t *testing.T) {
		t.Parallel()

		p, err := New() // DefaultConfig: audit disabled
		if err != nil {
			t.Fatalf("New() failed: %v", err)
		}
		defer func() { _ = p.Close() }()

		_, _ = p.Extract([]byte(`<html><body><p>ok</p></body></html>`))
		entries := p.GetAuditLog()
		if entries == nil {
			t.Error("GetAuditLog() on a no-audit processor = nil, want an empty non-nil slice")
		}
		if len(entries) != 0 {
			t.Errorf("GetAuditLog() on a no-audit processor = %d entries, want 0", len(entries))
		}
	})
}

// TestAuditCollectorNilReceiverSafety consolidates the former nil-receiver
// checks (TestAuditRecorderNilCollector, the "nil receiver safe"/"nil
// receiver"/"Record on nil collector is safe" subtests, the nil-Clear block of
// TestAuditCollectorDisabledLifecycle, and TestAuditCollectorNilReceiver-
// Accessors): *auditCollector satisfies internal.AuditRecorder, and every
// method is nil-receiver safe — a no-op or a zero value, never a panic.
func TestAuditCollectorNilReceiverSafety(t *testing.T) {
	t.Parallel()

	var c *auditCollector
	tests := []struct {
		name string
		call func(t *testing.T)
	}{
		{"RecordBlockedTag", func(t *testing.T) { c.RecordBlockedTag("script") }},
		{"RecordBlockedAttr", func(t *testing.T) { c.RecordBlockedAttr("onclick", "evil()") }},
		{"RecordBlockedURL", func(t *testing.T) { c.RecordBlockedURL("javascript:alert(1)", "xss") }},
		{"RecordInputViolation", func(t *testing.T) { c.RecordInputViolation(20, 10, "too large") }},
		{"RecordPathTraversal", func(t *testing.T) { c.RecordPathTraversal("../../../etc/passwd") }},
		{"RecordEncodingIssue", func(t *testing.T) { c.RecordEncodingIssue("windows-1252", "fallback encoding used") }},
		{"RecordTimeout", func(t *testing.T) { c.RecordTimeout(5 * time.Second) }},
		{"RecordDepthViolation", func(t *testing.T) { c.RecordDepthViolation(100, 50) }},
		{"Record", func(t *testing.T) { c.Record(AuditEntry{EventType: AuditEventBlockedTag}) }},
		{"Clear", func(t *testing.T) { c.Clear() }},
		{"GetEntries", func(t *testing.T) {
			if got := c.GetEntries(); got != nil {
				t.Errorf("nil GetEntries = %v, want nil", got)
			}
		}},
		{"Wait", func(t *testing.T) { c.Wait() }},
		{"Close", func(t *testing.T) {
			if err := c.Close(); err != nil {
				t.Errorf("nil Close = %v, want nil", err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.call(t)
		})
	}
}

// TestAuditCollectorRecordPathTraversal covers RecordPathTraversal's entry
// shape (the former "records when enabled" subtest folded into the sanitize
// table) and the disabled path.
func TestAuditCollectorRecordPathTraversal(t *testing.T) {
	t.Parallel()

	t.Run("path sanitized to base filename", func(t *testing.T) {
		t.Parallel()
		cfg := AuditConfig{Enabled: true, LogPathTraversal: true}
		c := newAuditCollector(cfg)
		defer func() { _ = c.Close() }()

		cases := []struct {
			input, want string
		}{
			{"../../../etc/passwd", "passwd"},
			{`..\..\Windows\System32\config\SAM`, "SAM"}, // Windows separators
			{"/etc/shadow", "shadow"},                    // absolute path
			{"passwd", "passwd"},                         // no separator
			{"/", ""},                                    // separator only
			{"", ""},                                     // empty
		}
		for _, tc := range cases {
			c.RecordPathTraversal(tc.input)
		}
		entries := c.GetEntries()
		if len(entries) != len(cases) {
			t.Fatalf("expected %d entries, got %d", len(cases), len(entries))
		}
		for i, tc := range cases {
			if entries[i].Path != tc.want {
				t.Errorf("entry %d (%q): Path = %q, want %q", i, tc.input, entries[i].Path, tc.want)
			}
			// Every entry carries the path-traversal event type, and the raw
			// path must not appear when IncludeRawValues is off (the folded-in
			// "records when enabled" checks).
			if entries[i].EventType != AuditEventPathTraversal {
				t.Errorf("entry %d (%q): EventType = %q, want %q", i, tc.input, entries[i].EventType, AuditEventPathTraversal)
			}
			if entries[i].RawValue != "" {
				t.Errorf("entry %d (%q): RawValue = %q, want empty when IncludeRawValues=false", i, tc.input, entries[i].RawValue)
			}
		}
	})

	t.Run("raw value kept when IncludeRawValues", func(t *testing.T) {
		t.Parallel()
		cfg := AuditConfig{Enabled: true, LogPathTraversal: true, IncludeRawValues: true}
		c := newAuditCollector(cfg)
		defer func() { _ = c.Close() }()

		c.RecordPathTraversal("../../../etc/passwd")
		entries := c.GetEntries()
		if len(entries) != 1 {
			t.Fatalf("expected 1 entry, got %d", len(entries))
		}
		if entries[0].Path != "passwd" {
			t.Errorf("Path = %q, want %q", entries[0].Path, "passwd")
		}
		if entries[0].RawValue != "../../../etc/passwd" {
			t.Errorf("RawValue = %q, want the full sanitized raw path", entries[0].RawValue)
		}
	})

	t.Run("no-op when disabled", func(t *testing.T) {
		t.Parallel()
		cfg := AuditConfig{Enabled: true, LogPathTraversal: false}
		c := newAuditCollector(cfg)
		defer func() { _ = c.Close() }()

		c.RecordPathTraversal("../../../etc/passwd")
		if len(c.GetEntries()) != 0 {
			t.Error("expected 0 entries when LogPathTraversal=false")
		}
	})
}

// TestAuditCollectorRecordFlags table-drives the per-event-type Record* gate
// (the want(logged) check) for five collector methods, consolidated from five
// former enabled/disabled test pairs. Each row records through one method,
// pins the flag-on entry (event type and level), the flag-off no-op, and the
// disabled-collector no-op; nil-receiver safety is pinned for every collector
// method by TestAuditCollectorNilReceiverSafety.
func TestAuditCollectorRecordFlags(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		record    func(c *auditCollector)
		flagField func(a *AuditConfig) *bool
		wantType  AuditEventType
		wantLevel AuditLevel
	}{
		{
			name:      "encoding issue",
			record:    func(c *auditCollector) { c.RecordEncodingIssue("windows-1252", "fallback encoding used") },
			flagField: func(a *AuditConfig) *bool { return &a.LogEncodingIssues },
			wantType:  AuditEventEncodingIssue,
			wantLevel: AuditLevelInfo,
		},
		{
			name:      "timeout",
			record:    func(c *auditCollector) { c.RecordTimeout(5 * time.Second) },
			flagField: func(a *AuditConfig) *bool { return &a.LogTimeouts },
			wantType:  AuditEventTimeout,
			wantLevel: AuditLevelWarning,
		},
		{
			name:      "blocked attr",
			record:    func(c *auditCollector) { c.RecordBlockedAttr("onclick", "evil()") },
			flagField: func(a *AuditConfig) *bool { return &a.LogBlockedAttrs },
			wantType:  AuditEventBlockedAttr,
			wantLevel: AuditLevelWarning,
		},
		{
			name:      "blocked URL",
			record:    func(c *auditCollector) { c.RecordBlockedURL("javascript:alert(1)", "xss") },
			flagField: func(a *AuditConfig) *bool { return &a.LogBlockedURLs },
			wantType:  AuditEventBlockedURL,
			wantLevel: AuditLevelWarning,
		},
		{
			name:      "depth violation",
			record:    func(c *auditCollector) { c.RecordDepthViolation(100, 50) },
			flagField: func(a *AuditConfig) *bool { return &a.LogDepthViolations },
			wantType:  AuditEventDepthViolation,
			wantLevel: AuditLevelWarning,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Flag on: exactly one entry with the expected type and level.
			onCfg := AuditConfig{Enabled: true}
			*tc.flagField(&onCfg) = true
			c := newAuditCollector(onCfg)
			defer func() { _ = c.Close() }()
			tc.record(c)
			entries := c.GetEntries()
			if len(entries) != 1 {
				t.Fatalf("flag on: expected 1 entry, got %d", len(entries))
			}
			if entries[0].EventType != tc.wantType {
				t.Errorf("flag on: EventType = %q, want %q", entries[0].EventType, tc.wantType)
			}
			if entries[0].Level != tc.wantLevel {
				t.Errorf("flag on: Level = %q, want %q", entries[0].Level, tc.wantLevel)
			}

			// Flag off: the per-event gate suppresses the entry entirely.
			offCfg := AuditConfig{Enabled: true}
			*tc.flagField(&offCfg) = false
			off := newAuditCollector(offCfg)
			defer func() { _ = off.Close() }()
			tc.record(off)
			if got := len(off.GetEntries()); got != 0 {
				t.Errorf("flag off: expected 0 entries, got %d", got)
			}

			// Disabled collector: Enabled=false suppresses every event
			// regardless of the per-event flags.
			disabled := newAuditCollector(AuditConfig{Enabled: false})
			defer func() { _ = disabled.Close() }()
			tc.record(disabled)
			if got := len(disabled.GetEntries()); got != 0 {
				t.Errorf("disabled: expected 0 entries, got %d", got)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Processor audit methods — non-nil branch coverage
// ---------------------------------------------------------------------------

// The processor GetAuditLog/ClearAuditLog non-nil-audit branches are covered
// by TestAuditRecorderExtractionLifecycle above (the former
// TestProcessorAuditMethodsWithAuditEnabled merged into it).

// TestAuditCollectorRecordRawValueTruncation pins the IncludeRawValues branch
// of auditCollector.Record at its boundaries (audit.go): the length cap, the
// rune-safe back-off (a cut must not split a multi-byte UTF-8 rune), and the
// entity-safe back-off (a cut must not split an &...; escape introduced by
// sanitizeRawValue). These branches are unreachable through extraction-level
// tests because sanitization raw values are short.
func TestAuditCollectorRecordRawValueTruncation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		maxLen      int
		rawValue    string
		wantRawTail string // expected RawValue after sanitize + truncate
	}{
		{
			name:        "short value passes through sanitized",
			maxLen:      200,
			rawValue:    "plain value",
			wantRawTail: "plain value",
		},
		{
			name:        "exact length boundary is not truncated",
			maxLen:      4,
			rawValue:    "abcd",
			wantRawTail: "abcd",
		},
		{
			name:        "cut backs off to rune boundary",
			maxLen:      2,
			rawValue:    "héllo", // é is 2 bytes; cut at byte 2 splits it
			wantRawTail: "h...",
		},
		{
			name:        "cut backs off in front of split entity",
			maxLen:      3,
			rawValue:    "a&b", // sanitized to "a&amp;b"; cut at 3 would split "&amp;"
			wantRawTail: "a...",
		},
		{
			name:        "zero max length disables truncation",
			maxLen:      0,
			rawValue:    "abc&<>",
			wantRawTail: "abc&amp;&lt;&gt;",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := AuditConfig{
				Enabled:            true,
				IncludeRawValues:   true,
				MaxRawValueLength:  tt.maxLen,
				LogInputViolations: true,
			}
			c := newAuditCollector(cfg)
			defer func() { _ = c.Close() }()

			c.Record(AuditEntry{EventType: AuditEventInputViolation, RawValue: tt.rawValue})

			entries := c.GetEntries()
			if len(entries) != 1 {
				t.Fatalf("expected 1 entry, got %d", len(entries))
			}
			if got := entries[0].RawValue; got != tt.wantRawTail {
				t.Errorf("RawValue = %q, want %q", got, tt.wantRawTail)
			}
		})
	}

	t.Run("raw value stripped when IncludeRawValues is false", func(t *testing.T) {
		t.Parallel()
		cfg := AuditConfig{Enabled: true, IncludeRawValues: false, LogInputViolations: true}
		c := newAuditCollector(cfg)
		defer func() { _ = c.Close() }()

		c.Record(AuditEntry{EventType: AuditEventInputViolation, RawValue: "secret-value"})

		entries := c.GetEntries()
		if len(entries) != 1 {
			t.Fatalf("expected 1 entry, got %d", len(entries))
		}
		if got := entries[0].RawValue; got != "" {
			t.Errorf("RawValue = %q, want empty when IncludeRawValues=false", got)
		}
	})

	t.Run("Record is a no-op when disabled", func(t *testing.T) {
		t.Parallel()
		cfg := AuditConfig{Enabled: false}
		c := newAuditCollector(cfg)
		defer func() { _ = c.Close() }()

		c.Record(AuditEntry{EventType: AuditEventBlockedTag})
		if entries := c.GetEntries(); len(entries) != 0 {
			t.Errorf("expected 0 entries when disabled, got %d", len(entries))
		}
	})
}

// TestChannelAuditSinkWriteAfterClose pins the isClosed guard of
// ChannelAuditSink.Write: writes after Close are silently ignored (no drop
// counted, no send on a closed channel).
func TestChannelAuditSinkWriteAfterClose(t *testing.T) {
	t.Parallel()

	sink := NewChannelAuditSink(10)
	if err := sink.Close(); err != nil {
		t.Fatalf("Close() failed: %v", err)
	}

	sink.Write(AuditEntry{EventType: AuditEventBlockedTag, Message: "late"}) // must not panic
	if got := sink.DroppedCount(); got != 0 {
		t.Errorf("DroppedCount() = %d, want 0 (post-close writes are ignored, not dropped)", got)
	}
}

// ---------------------------------------------------------------------------
// Audit entry bounding (GEN-001 security fixes)
// ---------------------------------------------------------------------------

// TestAuditRecordTruncatesURL verifies Record truncates AuditEntry.URL as the
// last line of defense: data URLs are exempt from maxURLLength upstream, and a
// recording site that forgets internal.TruncateAuditURL must not be able to
// flood the in-memory log or any sink with an arbitrarily large value.
func TestAuditRecordTruncatesURL(t *testing.T) {
	t.Parallel()

	collector := newAuditCollector(AuditConfig{
		Enabled:        true,
		LogBlockedURLs: true,
		Sink:           NewWriterAuditSink(io.Discard),
	})
	defer func() { _ = collector.Close() }()

	huge := strings.Repeat("A", 10_000)
	collector.RecordBlockedURL(huge, "test")

	entries := collector.GetEntries()
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(entries))
	}
	if got, want := entries[0].URL, internal.TruncateAuditURL(huge); got != want {
		t.Errorf("entry.URL = %d bytes, want the truncated form (%d bytes)", len(got), len(want))
	}
	if !strings.HasSuffix(entries[0].URL, "...[truncated]") {
		t.Error("entry.URL should carry the truncation marker")
	}
}

// TestAuditCollectorMaxEntriesEviction verifies the retention cap: when full,
// the oldest half of the entries are dropped in one move and the most recent
// events survive in order.
func TestAuditCollectorMaxEntriesEviction(t *testing.T) {
	t.Parallel()

	collector := newAuditCollector(AuditConfig{
		Enabled:        true,
		LogBlockedTags: true,
		MaxEntries:     4,
		Sink:           NewWriterAuditSink(io.Discard),
	})
	defer func() { _ = collector.Close() }()

	for i := range 5 {
		collector.RecordBlockedTag(fmt.Sprintf("tag-%d", i))
	}

	entries := collector.GetEntries()
	// Records 1..4 fill the cap; record 5 evicts the oldest half (2), leaving 3.
	if len(entries) != 3 {
		t.Fatalf("got %d entries, want 3", len(entries))
	}
	for i, want := range []string{"tag-2", "tag-3", "tag-4"} {
		if entries[i].Tag != want {
			t.Errorf("entries[%d].Tag = %q, want %q", i, entries[i].Tag, want)
		}
	}
}

// TestAuditCollectorZeroMaxEntriesUsesDefault verifies a zero MaxEntries
// (hand-built AuditConfig literals) falls back to the default cap instead of
// silently disabling retention.
func TestAuditCollectorZeroMaxEntriesUsesDefault(t *testing.T) {
	t.Parallel()

	collector := newAuditCollector(AuditConfig{Enabled: true})
	if collector.maxEntries != DefaultMaxAuditEntries {
		t.Errorf("maxEntries = %d, want default %d", collector.maxEntries, DefaultMaxAuditEntries)
	}
}

// TestConfigValidateAuditBounds table-drives the Audit config bounds through
// Config.Validate: MaxEntries retention limits and MaxRawValueLength caps.
func TestConfigValidateAuditBounds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		mutate  func(a *AuditConfig)
		field   string
		wantErr bool
	}{
		{name: "MaxEntries zero uses default", mutate: func(a *AuditConfig) { a.MaxEntries = 0 }},
		{name: "MaxEntries one", mutate: func(a *AuditConfig) { a.MaxEntries = 1 }},
		{name: "MaxEntries upper bound", mutate: func(a *AuditConfig) { a.MaxEntries = 100000 }},
		{
			name: "MaxEntries negative", field: "Audit.MaxEntries", wantErr: true,
			mutate: func(a *AuditConfig) { a.MaxEntries = -1 },
		},
		{
			name: "MaxEntries above upper bound", field: "Audit.MaxEntries", wantErr: true,
			mutate: func(a *AuditConfig) { a.MaxEntries = 100001 },
		},
		{name: "MaxRawValueLength zero uses default", mutate: func(a *AuditConfig) { a.MaxRawValueLength = 0 }},
		{
			name: "MaxRawValueLength negative", field: "Audit.MaxRawValueLength", wantErr: true,
			mutate: func(a *AuditConfig) { a.MaxRawValueLength = -1 },
		},
		{
			name: "MaxRawValueLength above cap", field: "Audit.MaxRawValueLength", wantErr: true,
			mutate: func(a *AuditConfig) { a.MaxRawValueLength = 8193 },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := DefaultConfig()
			tt.mutate(&cfg.Audit)
			err := cfg.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				var cfgErr *ConfigError
				if !errors.As(err, &cfgErr) || cfgErr.Field != tt.field {
					t.Errorf("error should be a *ConfigError on %s, got %v", tt.field, err)
				}
			}
		})
	}
}

// TestSinkConstructorsNoPanic pins the panic-protection contract on the
// audit sink constructors: public API must not panic on hostile caller input
// (a nil writer produced a logger that dereferenced nil on every Write; the
// former SEC003 prefix is being phased out of this repo's test names). The
// negative-channel-buffer clamp case lives with the other size boundaries in
// regressions_internal_test.go's TestChannelAuditSinkBufferClamped.
func TestSinkConstructorsNoPanic(t *testing.T) {
	t.Parallel()

	t.Run("nil logger writer falls back to stderr", func(t *testing.T) {
		t.Parallel()
		sink := NewLoggerAuditSinkWithWriter(nil)
		if sink == nil {
			t.Fatal("sink is nil")
		}
		sink.Write(AuditEntry{EventType: AuditEventBlockedTag, Message: "x"}) // must not panic
		if err := sink.Close(); err != nil {
			t.Errorf("Close() = %v, want nil", err)
		}
	})

	t.Run("nil writer sink is a no-op", func(t *testing.T) {
		t.Parallel()
		sink := NewWriterAuditSink(nil)
		sink.Write(AuditEntry{EventType: AuditEventBlockedTag, Message: "x"}) // must not panic
		if err := sink.Close(); err != nil {
			t.Errorf("Close() = %v, want nil", err)
		}
	})
}

// TestSinkDegenerateReceivers table-drives the SEC-003 degenerate-input
// contract across every exported sink type: a nil receiver, a zero value, a
// nil inner sink, and a zero-argument MultiSink must all be safe no-ops (or,
// where an entry can still be delivered, must not drop it on the floor).
func TestSinkDegenerateReceivers(t *testing.T) {
	t.Parallel()

	entry := AuditEntry{EventType: AuditEventBlockedTag, Level: AuditLevelInfo}
	tests := []struct {
		name string
		call func(t *testing.T)
	}{
		{"nil LoggerAuditSink Write and Close", func(t *testing.T) {
			var sink *LoggerAuditSink
			sink.Write(entry) // must not panic
			if err := sink.Close(); err != nil {
				t.Errorf("nil Close() = %v, want nil", err)
			}
		}},
		{"zero-value LoggerAuditSink Write", func(t *testing.T) {
			var sink LoggerAuditSink // zero value: nil logger field
			sink.Write(entry)
		}},
		// Zero-value ChannelAuditSink/WriterAuditSink rows carried over from
		// regressions_internal_test.go's deleted TestZeroValueSinksNoPanic: the
		// exported types are legal to build as zero values from outside the
		// package and must not crash on use.
		{"zero-value ChannelAuditSink Write drops and counts", func(t *testing.T) {
			var sink ChannelAuditSink // zero value: nil channel
			// Write on a nil channel: the shielded select drops (and counts) the
			// entry instead of blocking or panicking.
			sink.Write(entry)
			if got := sink.DroppedCount(); got != 1 {
				t.Errorf("DroppedCount() = %d, want 1 (nil channel drops)", got)
			}
			if ch := sink.Channel(); ch != nil {
				t.Error("Channel() on a zero-value sink = non-nil, want nil")
			}
			if err := sink.Close(); err != nil {
				t.Errorf("zero-value Close() = %v, want nil", err)
			}
		}},
		{"zero-value WriterAuditSink Write and Close", func(t *testing.T) {
			var sink WriterAuditSink // zero value: nil writer field
			sink.Write(entry)        // must not panic
			if err := sink.Close(); err != nil {
				t.Errorf("zero-value Close() = %v, want nil", err)
			}
		}},
		{"zero-value composite sinks Write and Close", func(t *testing.T) {
			var multi MultiSink
			multi.Write(entry) // must not panic
			if err := multi.Close(); err != nil {
				t.Errorf("zero-value MultiSink Close() = %v, want nil", err)
			}
			var filtered FilteredSink
			filtered.Write(entry) // must not panic
			var level LevelFilteredSink
			level.Write(entry) // must not panic
		}},
		{"nil WriterAuditSink Write", func(t *testing.T) {
			var sink *WriterAuditSink
			sink.Write(entry)
		}},
		{"WriterAuditSink over nil writer", func(t *testing.T) {
			sink := NewWriterAuditSink(nil)
			sink.Write(entry)
			if err := sink.Close(); err != nil {
				t.Errorf("Close() = %v, want nil", err)
			}
		}},
		{"nil ChannelAuditSink receiver methods", func(t *testing.T) {
			var sink *ChannelAuditSink
			if ch := sink.Channel(); ch != nil {
				t.Error("Channel() on nil sink = non-nil channel, want nil")
			}
			sink.Write(entry)
			if err := sink.Close(); err != nil {
				t.Errorf("nil Close() = %v, want nil", err)
			}
			if got := sink.DroppedCount(); got != 0 {
				t.Errorf("nil DroppedCount() = %d, want 0", got)
			}
		}},
		{"nil MultiSink Write and Close", func(t *testing.T) {
			var sink *MultiSink
			sink.Write(entry)
			if err := sink.Close(); err != nil {
				t.Errorf("nil Close() = %v, want nil", err)
			}
		}},
		{"zero-argument MultiSink", func(t *testing.T) {
			sink := NewMultiSink()
			sink.Write(entry)
			if err := sink.Close(); err != nil {
				t.Errorf("Close() = %v, want nil", err)
			}
		}},
		{"MultiSink skips nil inner sink", func(t *testing.T) {
			rec := &recordingSink{}
			NewMultiSink(nil, rec).Write(entry)
			if rec.count() != 1 {
				t.Errorf("entry not delivered past a nil inner sink: %+v", rec.entries)
			}
		}},
		{"nil FilteredSink receiver and nil inner sink", func(t *testing.T) {
			var sink *FilteredSink
			sink.Write(entry)
			if err := sink.Close(); err != nil {
				t.Errorf("nil Close() = %v, want nil", err)
			}
			NewFilteredSink(nil, nil).Write(entry) // nil underlying sink
		}},
		{"nil LevelFilteredSink receiver and nil inner sink", func(t *testing.T) {
			var sink *LevelFilteredSink
			sink.Write(entry)
			if err := sink.Close(); err != nil {
				t.Errorf("nil Close() = %v, want nil", err)
			}
			NewLevelFilteredSink(nil, AuditLevelWarning).Write(entry)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.call(t)
		})
	}
}

// ---------------------------------------------------------------------------
// D-002 P2 audit hardening (moved from the former
// audit_hardening_regression_test.go)
// ---------------------------------------------------------------------------

// TestAuditFieldsCapped pins the Record caps on every attacker-controlled
// string field: a hostile multi-megabyte on*-attribute name used to be
// retained in full in Attribute AND duplicated into Message per entry.
func TestAuditFieldsCapped(t *testing.T) {
	t.Parallel()

	c := newAuditCollector(AuditConfig{
		Enabled:         true,
		LogBlockedAttrs: true,
	})

	hugeAttr := "on" + strings.Repeat("A", 1_000_000)
	c.RecordBlockedAttr(hugeAttr, "x")

	entries := c.GetEntries()
	if len(entries) != 1 {
		t.Fatalf("GetEntries() = %d entries, want 1", len(entries))
	}
	e := entries[0]

	const capLimit = maxAuditFieldLength + len("...") + 64 // cap + marker + message prose headroom
	if len(e.Attribute) > maxAuditFieldLength+len("...") {
		t.Errorf("Attribute not capped: %d bytes", len(e.Attribute))
	}
	if len(e.Message) > capLimit {
		t.Errorf("Message not capped: %d bytes", len(e.Message))
	}
	if !strings.HasPrefix(e.Attribute, "onAAA") {
		t.Errorf("capped Attribute lost its head: %q", e.Attribute[:20])
	}
}

// TestMaxRawValueLengthZeroFallsBackToDefault pins the zero-fallback: a
// hand-built literal with zero MaxRawValueLength is exactly the pattern that
// previously disabled raw-value truncation entirely. Note the distinction
// from the direct-Record case in TestAuditCollectorRecordRawValueTruncation
// ("zero max length disables truncation"): RecordBlockedAttr applies the
// documented default cap, Record honors an explicit zero.
func TestMaxRawValueLengthZeroFallsBackToDefault(t *testing.T) {
	t.Parallel()

	c := newAuditCollector(AuditConfig{
		Enabled:          true,
		LogBlockedAttrs:  true,
		IncludeRawValues: true,
	})

	c.RecordBlockedAttr("onclick", strings.Repeat("v", 10_000))

	entries := c.GetEntries()
	if len(entries) != 1 {
		t.Fatalf("GetEntries() = %d entries, want 1", len(entries))
	}
	max := DefaultMaxRawValueLength + len("...")
	if len(entries[0].RawValue) > max {
		t.Errorf("RawValue not truncated under the default cap: %d bytes (cap %d)", len(entries[0].RawValue), max)
	}
}

func TestCloseReturnsAuditSinkError(t *testing.T) {
	t.Parallel()

	cfg := DefaultConfig()
	cfg.Audit.Enabled = true
	cfg.Audit.Sink = &closeErrSink{err: errors.New("sink close failed")}

	p, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := p.Close(); err == nil {
		t.Error("Close() = nil, want the audit sink's close error")
	} else if !strings.Contains(err.Error(), "sink close failed") {
		t.Errorf("Close() = %v, want the sink's close error", err)
	}
}

// ---------------------------------------------------------------------------
// Logger sink marshal-failure boundary ([FIX-001] boundary additions)
// ---------------------------------------------------------------------------

// TestLoggerAuditSinkMarshalFailure pins Write's json.Marshal error branch:
// an entry carrying an unmarshalable Metadata value must reach the logger as
// the "Failed to marshal audit entry" diagnostic instead of panicking or
// being silently dropped.
func TestLoggerAuditSinkMarshalFailure(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	sink := NewLoggerAuditSinkWithWriter(&buf)
	defer func() { _ = sink.Close() }()

	sink.Write(AuditEntry{
		EventType: AuditEventBlockedTag,
		Level:     AuditLevelInfo,
		Metadata:  map[string]any{"bad": make(chan int)},
	})

	out := buf.String()
	if !strings.Contains(out, "Failed to marshal audit entry") {
		t.Errorf("Write(unmarshalable entry) logged %q, want the marshal-failure diagnostic", out)
	}
}

// ============================================================================
// Truncation & Marshal-Failure Boundaries
// ============================================================================

// TestTruncateAuditFieldRuneBoundary pins the rune-safe cut of
// truncateAuditField: the cap lands mid-rune for multi-byte content, and the
// back-off loop must step to a rune boundary instead of splitting the UTF-8
// sequence. CJK characters are 3 bytes, so a 256-byte cut almost always starts
// inside one.
func TestTruncateAuditFieldRuneBoundary(t *testing.T) {
	t.Parallel()

	if got := truncateAuditField("short"); got != "short" {
		t.Errorf("short field mangled: %q", got)
	}

	// 100 CJK chars = 300 bytes: crosses the cap with the cut inside a rune.
	long := strings.Repeat("导", 100)
	got := truncateAuditField(long)
	if !strings.HasSuffix(got, "...") {
		t.Errorf("truncated field missing ellipsis suffix: %q", got)
	}
	if !utf8.ValidString(got) {
		t.Errorf("truncated field is not valid UTF-8 (rune split): %q", got)
	}
	if got := truncateAuditField(strings.Repeat("a", maxAuditFieldLength)); len(got) != maxAuditFieldLength {
		t.Errorf("field exactly at cap should pass through, got len %d", len(got))
	}
}

// TestWriterAuditSinkMarshalError drives the json.Marshal failure branch of
// WriterAuditSink.Write: a Metadata value json cannot encode (a func) makes
// Marshal fail, and the sink must report the drop via the standard logger
// instead of panicking or writing a broken line.
func TestWriterAuditSinkMarshalError(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })

	sink := NewWriterAuditSink(&bytes.Buffer{})
	sink.Write(AuditEntry{
		EventType: AuditEventEncodingIssue,
		Message:   "marshal must fail",
		Metadata:  map[string]any{"fn": func() {}}, // func values are not JSON-encodable
	})

	if !strings.Contains(buf.String(), "Failed to marshal audit entry") {
		t.Errorf("marshal failure not reported to the logger: %q", buf.String())
	}
}

// TestAuditCollectorDisabledLifecycle pins the disabled-collector lifecycle
// edge: a collector built with Enabled=false has no sink, so Close is a nil
// no-op. (The former nil-receiver Clear/GetEntries/Wait/Close assertions now
// live in TestAuditCollectorNilReceiverSafety.)
func TestAuditCollectorDisabledLifecycle(t *testing.T) {
	t.Parallel()

	c := newAuditCollector(AuditConfig{Enabled: false})
	if err := c.Close(); err != nil {
		t.Errorf("disabled collector Close = %v, want nil", err)
	}
}
