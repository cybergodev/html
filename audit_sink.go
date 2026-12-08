// audit_sink.go holds the built-in AuditSink implementations (logger, writer,
// channel, multi, and filtered variants) split out of audit.go, which carried
// the audit types and collector alongside them; the test file was already
// named audit_sink_test.go.

package html

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"strings"
	"sync"
	"sync/atomic"
)

// ---- Built-in Audit Sinks ----

// LoggerAuditSink writes audit entries to a standard logger.
type LoggerAuditSink struct {
	logger *log.Logger
}

// NewLoggerAuditSink creates a new sink that writes to the default logger.
func NewLoggerAuditSink() *LoggerAuditSink {
	return &LoggerAuditSink{
		logger: log.New(os.Stderr, "[AUDIT] ", log.LstdFlags),
	}
}

// NewLoggerAuditSinkWithWriter creates a new sink that writes to the specified writer.
// A nil w falls back to the default stderr logger (the NewLoggerAuditSink destination): log.Logger would otherwise dereference the nil writer on every Write,
// and this constructor is public API, which must not hand back an object that panics on use.
func NewLoggerAuditSinkWithWriter(w io.Writer) *LoggerAuditSink {
	if w == nil {
		w = os.Stderr
	}
	return &LoggerAuditSink{
		logger: log.New(w, "[AUDIT] ", log.LstdFlags),
	}
}

// Write writes an audit entry to the logger.
//
// A nil logger is treated as "no destination" rather than dereferenced: the exported type can be built as a zero value from outside the package (`var s html.LoggerAuditSink`),
// and a logging call in that state must not panic the caller's process.
func (s *LoggerAuditSink) Write(entry AuditEntry) {
	if s == nil || s.logger == nil {
		return
	}
	data, err := json.Marshal(entry)
	if err != nil {
		s.logger.Printf("Failed to marshal audit entry: %v", err)
		return
	}
	s.logger.Printf("%s", data)
}

// Close is a no-op for the logger sink.
func (s *LoggerAuditSink) Close() error {
	return nil
}

// ChannelAuditSink sends audit entries to a channel.
// Useful for integrating with external logging systems.
// Use DroppedCount() to check if any entries were discarded due to a full buffer.
type ChannelAuditSink struct {
	ch       chan AuditEntry
	closeMu  sync.RWMutex
	isClosed bool
	dropped  atomic.Int64
}

// maxChannelAuditSinkBuffer bounds the channel buffer NewChannelAuditSink will allocate.
// A channel is charged its full capacity up front (AuditEntry is ~192 B),
// so an unchecked size is a one-line out-of-memory abort: make(chan, 1<<40) asks for ~200 TB and the runtime aborts the process,
// which recover cannot intercept (a fatal allocation failure is not a panic).
// The ceiling is the audit subsystem's own retention cap (maxConfigAuditEntries): a backlog larger than the number of entries the library itself will ever retain is not a buffer,
// it is an allocation accident.
const maxChannelAuditSinkBuffer = maxConfigAuditEntries

// NewChannelAuditSink creates a new sink that sends entries to a channel.
// The channel should be consumed promptly: when the buffer is full,
// further entries are dropped and counted (see DroppedCount) rather than blocking.
//
// A negative bufferSize is clamped to 0 (an unbuffered channel),
// and a size above an internal ceiling is clamped to that ceiling,
// so the constructor never panics on caller input.
func NewChannelAuditSink(bufferSize int) *ChannelAuditSink {
	if bufferSize < 0 {
		bufferSize = 0
	}
	if bufferSize > maxChannelAuditSinkBuffer {
		bufferSize = maxChannelAuditSinkBuffer
	}
	return &ChannelAuditSink{
		ch: make(chan AuditEntry, bufferSize),
	}
}

// Write sends an audit entry to the channel.
// If the channel is full, the entry is dropped and the drop counter is incremented.
func (s *ChannelAuditSink) Write(entry AuditEntry) {
	if s == nil {
		return
	}
	s.closeMu.RLock()
	defer s.closeMu.RUnlock()
	if s.isClosed {
		return
	}
	select {
	case s.ch <- entry:
	default:
		s.dropped.Add(1)
	}
}

// Channel returns the channel for receiving audit entries.
// It returns nil for a nil sink, matching the nil-safety of Write, Close, and DroppedCount.
func (s *ChannelAuditSink) Channel() <-chan AuditEntry {
	if s == nil {
		return nil
	}
	return s.ch
}

// DroppedCount returns the number of audit entries that were discarded because the channel buffer was full.
func (s *ChannelAuditSink) DroppedCount() int64 {
	if s == nil {
		return 0
	}
	return s.dropped.Load()
}

// Close closes the channel.
// Safe to call multiple times - only the first call will close the channel.
//
// A zero-value sink has no channel to close,
// so Close is a no-op there rather than a panic ("close of nil channel"): the exported type may be built as a zero value from outside the package.
func (s *ChannelAuditSink) Close() error {
	if s == nil || s.ch == nil {
		return nil
	}
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	if s.isClosed {
		return nil
	}
	s.isClosed = true
	close(s.ch)
	return nil
}

// WriterAuditSink writes audit entries to an io.Writer as JSON lines.
type WriterAuditSink struct {
	mu     sync.Mutex
	writer io.Writer
}

// NewWriterAuditSink creates a new sink that writes to the specified writer.
func NewWriterAuditSink(w io.Writer) *WriterAuditSink {
	return &WriterAuditSink{writer: w}
}

// Write writes an audit entry to the writer.
// Marshal errors are logged to the standard logger for diagnosability,
// consistent with LoggerAuditSink.Write.
func (s *WriterAuditSink) Write(entry AuditEntry) {
	if s == nil || s.writer == nil {
		return
	}
	data, err := json.Marshal(entry)
	if err != nil {
		log.Printf("Failed to marshal audit entry: %v", err)
		return
	}
	// Append the newline before writing so the JSON line and its terminator go out as one Write: two writes let output from other users of the same io.Writer (e.g. a shared os.Stdout) interleave between them.
	data = append(data, '\n')
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.writer.Write(data); err != nil {
		// A failed write drops the entry entirely; say so,
		// mirroring the marshal branch above — a silent return hid real delivery failures (disk full, closed file, broken pipe).
		log.Printf("Failed to write audit entry: %v", err)
	}
}

// Close is a no-op for the writer sink.
func (s *WriterAuditSink) Close() error {
	return nil
}

// MultiSink wraps multiple sinks into a single sink.
type MultiSink struct {
	sinks []AuditSink
}

// NewMultiSink creates a new sink that writes to all provided sinks.
func NewMultiSink(sinks ...AuditSink) *MultiSink {
	return &MultiSink{sinks: sinks}
}

// Write writes an audit entry to all sinks.
// Each child write is individually panic-isolated: a misbehaving sink is skipped for the entry and the sinks after it still receive it.
// Without per-child isolation the panic would unwind the whole fan-out at the first child,
// silently disabling every sink listed after the broken one.
func (s *MultiSink) Write(entry AuditEntry) {
	if s == nil {
		return
	}
	for _, sink := range s.sinks {
		if sink != nil {
			func() {
				defer func() {
					_ = recover() // skip a panicking child; see comment above
				}()
				sink.Write(entry)
			}()
		}
	}
}

// Close closes all sinks and joins every error returned (Go 1.20+ errors.Join) rather than silently dropping all but the last.
// For an audit subsystem, losing close errors from earlier sinks hides real delivery failures.
func (s *MultiSink) Close() error {
	if s == nil {
		return nil
	}
	var errs []error
	for _, sink := range s.sinks {
		if sink != nil {
			if err := sink.Close(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// FilteredSink filters audit entries before writing to the underlying sink.
type FilteredSink struct {
	sink   AuditSink
	filter func(AuditEntry) bool
}

// NewFilteredSink creates a new sink that filters entries.
func NewFilteredSink(sink AuditSink, filter func(AuditEntry) bool) *FilteredSink {
	return &FilteredSink{sink: sink, filter: filter}
}

// Write writes an audit entry if it passes the filter.
func (s *FilteredSink) Write(entry AuditEntry) {
	if s == nil || s.sink == nil {
		return
	}
	if s.filter == nil || s.filter(entry) {
		s.sink.Write(entry)
	}
}

// Close closes the underlying sink.
func (s *FilteredSink) Close() error {
	if s == nil || s.sink == nil {
		return nil
	}
	return s.sink.Close()
}

// LevelFilteredSink only writes entries at or above the specified level.
type LevelFilteredSink struct {
	sink     AuditSink
	minLevel AuditLevel
}

// NewLevelFilteredSink creates a new sink that filters by level.
// NewLevelFilteredSink wraps sink and forwards only entries at minLevel or above. minLevel is lowercased so a hand-written "Critical" ranks the same as the AuditLevelCritical constant instead of falling into the unknown-level rank 0,
// which passes every entry.
// That fail-open also applies to genuinely unknown level strings (e.g. a typo such as "warn"): an unrecognized minLevel disables filtering and every entry is forwarded,
// so callers should pass one of the AuditLevelInfo/AuditLevelWarning/AuditLevelCritical constants.
func NewLevelFilteredSink(sink AuditSink, minLevel AuditLevel) *LevelFilteredSink {
	return &LevelFilteredSink{sink: sink, minLevel: AuditLevel(strings.ToLower(string(minLevel)))}
}

// Write writes an audit entry if it meets the minimum level.
func (s *LevelFilteredSink) Write(entry AuditEntry) {
	if s == nil || s.sink == nil {
		return
	}
	if s.meetsLevel(entry.Level) {
		s.sink.Write(entry)
	}
}

// Close closes the underlying sink.
func (s *LevelFilteredSink) Close() error {
	if s == nil || s.sink == nil {
		return nil
	}
	return s.sink.Close()
}

// auditLevelRank orders audit levels by severity.
// Hoisted to package scope so LevelFilteredSink.meetsLevel does not allocate a map on every Write call.
var auditLevelRank = map[AuditLevel]int{
	AuditLevelInfo:     0,
	AuditLevelWarning:  1,
	AuditLevelCritical: 2,
}

func (s *LevelFilteredSink) meetsLevel(level AuditLevel) bool {
	return auditLevelRank[level] >= auditLevelRank[s.minLevel]
}

// sanitizeRawValue escapes HTML-special characters in audit raw values to prevent XSS when logs are rendered in HTML contexts (browsers, SIEM dashboards).
func sanitizeRawValue(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	s = strings.ReplaceAll(s, "'", "&#39;")
	return s
}
