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
	"strings"
	"sync"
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
}

// New creates a new Engine with a fresh Executor.
func New() *Engine {
	return &Engine{
		handle: C.vecdb_new(),
	}
}

// NewWithWAL creates a new Engine and replays the WAL file if it exists,
// then opens the WAL in append mode for new writes.
func NewWithWAL(walPath string) (*Engine, error) {
	e := &Engine{
		handle:  C.vecdb_new(),
		walPath: walPath,
	}

	// Replay existing WAL
	if _, err := os.Stat(walPath); err == nil {
		f, err := os.Open(walPath)
		if err != nil {
			return nil, fmt.Errorf("open WAL for replay: %w", err)
		}
		count := 0
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				continue
			}
			csql := C.CString(line)
			cresult := C.vecdb_execute(e.handle, csql)
			result := C.GoString(cresult)
			C.vecdb_free_string(cresult)
			C.free(unsafe.Pointer(csql))

			if len(result) >= 6 && result[:6] == "Error:" {
				fmt.Printf("WAL replay warning: %s\n  statement: %s\n", result, line)
				continue
			}
			count++
		}
		f.Close()
		if err := scanner.Err(); err != nil {
			return nil, fmt.Errorf("reading WAL: %w", err)
		}
		fmt.Printf("WAL: replayed %d statement(s)\n", count)
	}

	// Open WAL in append mode for new writes
	f, err := os.OpenFile(walPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return nil, fmt.Errorf("open WAL for append: %w", err)
	}
	e.walFile = f

	return e, nil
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

// isReadOnly checks if the SQL statement is a read-only query.
func isReadOnly(sql string) bool {
	trimmed := strings.TrimSpace(sql)
	upper := strings.ToUpper(trimmed)
	return strings.HasPrefix(upper, "SELECT") ||
		strings.HasPrefix(upper, "SHOW") ||
		strings.HasPrefix(upper, "DESCRIBE")
}

// Execute runs a SQL statement and returns the result string.
// Returns the result and whether it was an error.
func (e *Engine) Execute(sql string) (string, bool) {
	if isReadOnly(sql) {
		e.mu.RLock()
		defer e.mu.RUnlock()
	} else {
		e.mu.Lock()
		defer e.mu.Unlock()
	}

	csql := C.CString(sql)
	defer C.free(unsafe.Pointer(csql))

	cresult := C.vecdb_execute(e.handle, csql)
	defer C.vecdb_free_string(cresult)

	result := C.GoString(cresult)

	// The Executor returns error messages starting with "Error:"
	isError := len(result) >= 6 && result[:6] == "Error:"
	return result, isError
}

// Close syncs/closes the WAL file and destroys the underlying Executor.
func (e *Engine) Close() {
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
