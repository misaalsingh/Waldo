package router

/*
#cgo CFLAGS: -I${SRCDIR}/../../api
#cgo LDFLAGS: -L${SRCDIR}/../../build/lib -lvecdb -lstdc++
#include "vecdb_capi.h"
#include <stdlib.h>
*/
import "C"
import (
	"encoding/json"
	"fmt"
	"unsafe"
)

// OpType classifies the SQL operation.
type OpType int

const (
	READ    OpType = iota // SELECT, SHOW, DESCRIBE
	WRITE                 // INSERT, UPDATE, DELETE
	DDL                   // CREATE, DROP, ALTER, TRUNCATE
	CONTROL               // BEGIN, COMMIT, ROLLBACK
)

func (o OpType) String() string {
	switch o {
	case READ:
		return "READ"
	case WRITE:
		return "WRITE"
	case DDL:
		return "DDL"
	case CONTROL:
		return "CONTROL"
	default:
		return "UNKNOWN"
	}
}

// QueryMetadata holds the parsed classification of a SQL statement.
type QueryMetadata struct {
	Op               OpType
	Tables           []string
	EqualityBindings map[string]string
	IsMutating       bool
}

// rawMetadata matches the JSON returned by vecdb_extract_metadata.
type rawMetadata struct {
	Op         string            `json:"op"`
	Tables     []string          `json:"tables"`
	Bindings   map[string]string `json:"bindings"`
	IsMutating bool              `json:"is_mutating"`
	Error      string            `json:"error"`
}

// Extract parses a SQL string and returns structured metadata about the query.
// It does not execute the query — pure classification.
func Extract(sql string) (QueryMetadata, error) {
	csql := C.CString(sql)
	defer C.free(unsafe.Pointer(csql))

	cresult := C.vecdb_extract_metadata(csql)
	defer C.vecdb_free_string(cresult)

	jsonStr := C.GoString(cresult)

	var raw rawMetadata
	if err := json.Unmarshal([]byte(jsonStr), &raw); err != nil {
		return QueryMetadata{}, fmt.Errorf("failed to parse metadata JSON: %w", err)
	}

	if raw.Error != "" {
		return QueryMetadata{}, fmt.Errorf("parse error: %s", raw.Error)
	}

	var op OpType
	switch raw.Op {
	case "READ":
		op = READ
	case "WRITE":
		op = WRITE
	case "DDL":
		op = DDL
	case "CONTROL":
		op = CONTROL
	default:
		return QueryMetadata{}, fmt.Errorf("unknown op type: %s", raw.Op)
	}

	// Ensure non-nil maps/slices
	tables := raw.Tables
	if tables == nil {
		tables = []string{}
	}
	bindings := raw.Bindings
	if bindings == nil {
		bindings = map[string]string{}
	}

	return QueryMetadata{
		Op:               op,
		Tables:           tables,
		EqualityBindings: bindings,
		IsMutating:       raw.IsMutating,
	}, nil
}
