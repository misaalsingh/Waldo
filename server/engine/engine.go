package engine

/*
#cgo CFLAGS: -I${SRCDIR}/../../api
#cgo LDFLAGS: -L${SRCDIR}/../../build/lib -lvecdb -lstdc++
#include "vecdb_capi.h"
#include <stdlib.h>
*/
import "C"
import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"
)

// Engine wraps the C++ Executor behind a read-write mutex.
// SELECT, SHOW, and DESCRIBE acquire a read lock (concurrent reads).
// All other statements acquire a write lock (exclusive access).
type Engine struct {
	mu      sync.RWMutex
	handle  C.vecdb_handle
	walFile *os.File
	walPath string

	// Snapshot support
	viewDDLs         map[string]string // view name → original CREATE VIEW SQL
	mutationCount    int64             // mutations since last snapshot
	snapshotInterval int64             // auto-snapshot after this many mutations (0 = disabled)
	dataDir          string            // parent dir for snapshots/ and wal.log
	maxSnapshots     int               // max snapshots to keep (default 5)

	// Replication support (Phase 31)
	lastSequence uint64 // highest WAL sequence number seen during replay

	// Transaction support (Phase 26)
	txnActive bool
	txnWALBuf []string
	txnTimer  *time.Timer
}

// New creates a new Engine with a fresh Executor.
func New() *Engine {
	return &Engine{
		handle:       C.vecdb_new(),
		viewDDLs:     make(map[string]string),
		maxSnapshots: 5,
	}
}

// NewWithWAL creates a new Engine with snapshot-aware recovery:
// 1. If a snapshot exists, replay it first
// 2. Then replay the WAL (which only contains post-snapshot mutations)
// 3. Open WAL in append mode for new writes
func NewWithWAL(walPath string) (*Engine, error) {
	dataDir := filepath.Dir(walPath)
	e := &Engine{
		handle:       C.vecdb_new(),
		walPath:      walPath,
		viewDDLs:     make(map[string]string),
		dataDir:      dataDir,
		maxSnapshots: 5,
	}

	snapshotDir := filepath.Join(dataDir, "snapshots")
	snapshotPath := findLatestSnapshot(snapshotDir)

	// Replay snapshot if one exists
	if snapshotPath != "" {
		count, skipped := e.replayFile(snapshotPath, "snapshot")
		fmt.Printf("snapshot: replayed %d statement(s)", count)
		if skipped > 0 {
			fmt.Printf(", skipped %d corrupt line(s)", skipped)
		}
		fmt.Println()
	}

	// Replay WAL (post-snapshot mutations)
	if _, err := os.Stat(walPath); err == nil {
		count, skipped := e.replayFile(walPath, "WAL")
		fmt.Printf("WAL: replayed %d statement(s)", count)
		if skipped > 0 {
			fmt.Printf(", skipped %d corrupt line(s)", skipped)
		}
		fmt.Println()
	}

	// Open WAL in append mode for new writes
	f, err := os.OpenFile(walPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return nil, fmt.Errorf("open WAL for append: %w", err)
	}
	e.walFile = f

	return e, nil
}

// replayFile replays SQL statements from a file (snapshot or WAL).
// Handles both sequenced format ("42 INSERT INTO ...") and old format (raw SQL).
// Returns the count of successfully replayed statements and skipped lines.
func (e *Engine) replayFile(path, label string) (int, int) {
	f, err := os.Open(path)
	if err != nil {
		fmt.Printf("%s: could not open %s: %v\n", label, path, err)
		return 0, 0
	}
	defer f.Close()

	count := 0
	skipped := 0
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "--") {
			continue // skip empty lines and SQL comments
		}
		if !isValidWALLine(line) {
			skipped++
			continue
		}

		// Parse sequenced WAL format: "<seq> <sql>"
		sql := line
		if seq, sqlPart := parseSequencedLine(line); sqlPart != "" {
			sql = sqlPart
			if seq > e.lastSequence {
				e.lastSequence = seq
			}
		}

		csql := C.CString(sql)
		cresult := C.vecdb_execute(e.handle, csql)
		result := C.GoString(cresult)
		C.vecdb_free_string(cresult)
		C.free(unsafe.Pointer(csql))

		if len(result) >= 6 && result[:6] == "Error:" {
			fmt.Printf("%s replay warning: %s\n  statement: %s\n", label, result, sql)
			skipped++
			continue
		}

		// Track view DDLs during replay
		e.trackViewFromSQL(sql)
		count++
	}
	if err := scanner.Err(); err != nil {
		fmt.Printf("%s: error reading %s: %v\n", label, path, err)
	}
	return count, skipped
}

// parseSequencedLine tries to parse a line as "<uint64> <sql>".
// Returns (sequence, sql) if the line is sequenced, or (0, "") if not.
func parseSequencedLine(line string) (uint64, string) {
	idx := strings.IndexByte(line, ' ')
	if idx < 1 {
		return 0, ""
	}
	seq, err := strconv.ParseUint(line[:idx], 10, 64)
	if err != nil {
		return 0, ""
	}
	return seq, line[idx+1:]
}

// AppendWAL writes a SQL statement to the WAL file.
func (e *Engine) AppendWAL(sql string) error {
	if e.walFile == nil {
		return nil
	}
	if _, err := e.walFile.WriteString(sql + "\n"); err != nil {
		return err
	}
	return e.walFile.Sync()
}

// AppendWALRaw writes a pre-formatted line (e.g. sequenced) directly to the WAL file.
// Used by followers receiving sequenced entries from the leader.
func (e *Engine) AppendWALRaw(line string) error {
	if e.walFile == nil {
		return nil
	}
	if _, err := e.walFile.WriteString(line + "\n"); err != nil {
		return err
	}
	return e.walFile.Sync()
}

// LastSequence returns the highest WAL sequence number seen during replay.
func (e *Engine) LastSequence() uint64 {
	return e.lastSequence
}

// WALPath returns the path to this engine's WAL file.
func (e *Engine) WALPath() string {
	return e.walPath
}

// isReadOnly checks if the SQL statement is a read-only query.
func isReadOnly(sql string) bool {
	trimmed := strings.TrimSpace(sql)
	upper := strings.ToUpper(trimmed)
	return strings.HasPrefix(upper, "SELECT") ||
		strings.HasPrefix(upper, "SHOW") ||
		strings.HasPrefix(upper, "DESCRIBE")
}

// isTransactionCmd checks if the SQL is a transaction control statement.
func isTransactionCmd(sql string) string {
	upper := strings.ToUpper(strings.TrimRight(strings.TrimSpace(sql), ";"))
	if upper == "BEGIN" || upper == "BEGIN TRANSACTION" {
		return "BEGIN"
	}
	if upper == "COMMIT" {
		return "COMMIT"
	}
	if upper == "ROLLBACK" {
		return "ROLLBACK"
	}
	return ""
}

// executeRaw calls into the C++ executor without any locking.
func (e *Engine) executeRaw(sql string) (string, bool) {
	csql := C.CString(sql)
	defer C.free(unsafe.Pointer(csql))

	cresult := C.vecdb_execute(e.handle, csql)
	defer C.vecdb_free_string(cresult)

	result := C.GoString(cresult)
	isError := len(result) >= 6 && result[:6] == "Error:"
	return result, isError
}

// Execute runs a SQL statement and returns the result string.
// Returns the result and whether it was an error.
func (e *Engine) Execute(sql string) (string, bool) {
	txnCmd := isTransactionCmd(sql)

	switch txnCmd {
	case "BEGIN":
		// Acquire exclusive write lock and hold it for the duration of the txn
		e.mu.Lock()
		// Do NOT defer unlock — it stays held until COMMIT/ROLLBACK

		result, isError := e.executeRaw(sql)
		if isError {
			e.mu.Unlock()
			return result, isError
		}

		e.txnActive = true
		e.txnWALBuf = nil

		// Start 30s timeout timer for implicit rollback
		e.txnTimer = time.AfterFunc(30*time.Second, func() {
			e.implicitRollback()
		})

		return result, isError

	case "COMMIT":
		if !e.txnActive {
			return e.executeRaw(sql)
		}

		result, isError := e.executeRaw(sql)
		if isError {
			return result, isError
		}

		// Flush buffered WAL entries
		for _, walSQL := range e.txnWALBuf {
			if err := e.AppendWAL(walSQL); err != nil {
				fmt.Fprintf(os.Stderr, "WAL write error during COMMIT: %v\n", err)
			}
		}

		// Stop timer, clean up txn state, release lock
		if e.txnTimer != nil {
			e.txnTimer.Stop()
			e.txnTimer = nil
		}
		e.txnWALBuf = nil
		e.txnActive = false
		e.mu.Unlock()

		return result, isError

	case "ROLLBACK":
		if !e.txnActive {
			return e.executeRaw(sql)
		}

		result, isError := e.executeRaw(sql)

		// Discard WAL buffer, stop timer, release lock
		if e.txnTimer != nil {
			e.txnTimer.Stop()
			e.txnTimer = nil
		}
		e.txnWALBuf = nil
		e.txnActive = false
		e.mu.Unlock()

		return result, isError

	default:
		// Normal statement
		if e.txnActive {
			// Lock already held — execute directly, reset timer
			if e.txnTimer != nil {
				e.txnTimer.Reset(30 * time.Second)
			}
			return e.executeRaw(sql)
		}

		// Non-transactional: use existing read/write lock pattern
		if isReadOnly(sql) {
			e.mu.RLock()
			defer e.mu.RUnlock()
		} else {
			e.mu.Lock()
			defer e.mu.Unlock()
		}

		return e.executeRaw(sql)
	}
}

// IsInTransaction returns whether a transaction is currently active.
func (e *Engine) IsInTransaction() bool {
	return e.txnActive
}

// BufferWAL adds a SQL statement to the transaction WAL buffer.
func (e *Engine) BufferWAL(sql string) {
	e.txnWALBuf = append(e.txnWALBuf, sql)
}

// implicitRollback is called by the timeout timer to auto-rollback an abandoned txn.
func (e *Engine) implicitRollback() {
	if !e.txnActive {
		return
	}
	fmt.Fprintf(os.Stderr, "transaction timeout: implicit ROLLBACK\n")

	e.executeRaw("ROLLBACK")
	e.txnWALBuf = nil
	e.txnActive = false
	e.txnTimer = nil
	e.mu.Unlock()
}

// TrackViewDDL records the DDL for a view (called when CREATE VIEW succeeds).
func (e *Engine) TrackViewDDL(name, sql string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.viewDDLs[name] = sql
}

// RemoveViewDDL removes a tracked view DDL (called when DROP VIEW succeeds).
func (e *Engine) RemoveViewDDL(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.viewDDLs, name)
}

// SetSnapshotInterval sets the auto-snapshot mutation threshold.
func (e *Engine) SetSnapshotInterval(n int64) {
	e.snapshotInterval = n
}

// IncrementMutations increments the mutation counter and triggers auto-snapshot
// if the interval threshold is reached. Returns true if a snapshot was triggered.
func (e *Engine) IncrementMutations() bool {
	e.mutationCount++
	if e.snapshotInterval > 0 && e.mutationCount >= e.snapshotInterval && e.dataDir != "" {
		e.mutationCount = 0
		snapshotDir := filepath.Join(e.dataDir, "snapshots")
		info, err := e.GenerateSnapshot(snapshotDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "auto-snapshot error: %v\n", err)
			return false
		}
		if err := e.CompactWAL(); err != nil {
			fmt.Fprintf(os.Stderr, "auto-compact error: %v\n", err)
		}
		cleanupSnapshots(snapshotDir, e.maxSnapshots)
		fmt.Printf("auto-snapshot: %s (%d tables, %d rows)\n", info.Path, info.TableCount, info.RowCount)
		return true
	}
	return false
}

// SnapshotAndCompact creates a snapshot and compacts the WAL. Used for manual SNAPSHOT command
// and shutdown snapshots.
func (e *Engine) SnapshotAndCompact() (SnapshotInfo, error) {
	if e.dataDir == "" {
		return SnapshotInfo{}, fmt.Errorf("no data directory configured")
	}
	snapshotDir := filepath.Join(e.dataDir, "snapshots")
	info, err := e.GenerateSnapshot(snapshotDir)
	if err != nil {
		return info, err
	}
	if err := e.CompactWAL(); err != nil {
		return info, fmt.Errorf("snapshot succeeded but WAL compaction failed: %w", err)
	}
	cleanupSnapshots(snapshotDir, e.maxSnapshots)
	e.mutationCount = 0
	return info, nil
}

// trackViewFromSQL extracts view name from CREATE/DROP VIEW statements during replay.
func (e *Engine) trackViewFromSQL(sql string) {
	upper := strings.ToUpper(strings.TrimSpace(sql))
	if strings.HasPrefix(upper, "CREATE VIEW") {
		// Extract view name: CREATE VIEW <name> AS ...
		trimmed := strings.TrimSpace(sql)
		parts := strings.Fields(trimmed)
		if len(parts) >= 3 {
			name := parts[2]
			e.viewDDLs[name] = strings.TrimRight(trimmed, ";") + ";"
		}
	} else if strings.HasPrefix(upper, "DROP VIEW") {
		parts := strings.Fields(strings.TrimSpace(sql))
		if len(parts) >= 3 {
			name := strings.TrimRight(parts[2], ";")
			delete(e.viewDDLs, name)
		}
	}
}

// cString, freeString, cExecute, freeResult, goString wrap C calls for use
// from other files in this package (only engine.go has import "C").
func cString(s string) *C.char     { return C.CString(s) }
func freeString(p *C.char)         { C.free(unsafe.Pointer(p)) }
func cExecute(h C.vecdb_handle, s *C.char) *C.char { return C.vecdb_execute(h, s) }
func freeResult(p *C.char)         { C.vecdb_free_string(p) }
func goString(p *C.char) string    { return C.GoString(p) }

// Close syncs/closes the WAL file and destroys the underlying Executor.
func (e *Engine) Close() {
	// If a transaction is active, rollback before closing
	if e.txnActive {
		e.implicitRollback()
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.walFile != nil {
		e.walFile.Sync()
		e.walFile.Close()
		e.walFile = nil
	}

	if e.handle != nil {
		C.vecdb_free(e.handle)
		e.handle = nil
	}
}
