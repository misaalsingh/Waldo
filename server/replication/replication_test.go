package replication

import (
	"os"
	"path/filepath"
	"testing"
)

// --- Sequencer tests ---

func TestSequencerStartsAtZero(t *testing.T) {
	s := NewSequencer(0)
	if got := s.Current(); got != 0 {
		t.Errorf("Current() = %d, want 0", got)
	}
}

func TestSequencerNext(t *testing.T) {
	s := NewSequencer(0)
	if got := s.Next(); got != 1 {
		t.Errorf("Next() = %d, want 1", got)
	}
	if got := s.Next(); got != 2 {
		t.Errorf("Next() = %d, want 2", got)
	}
	if got := s.Current(); got != 2 {
		t.Errorf("Current() = %d, want 2", got)
	}
}

func TestSequencerStartsFromLastSeq(t *testing.T) {
	s := NewSequencer(100)
	if got := s.Current(); got != 100 {
		t.Errorf("Current() = %d, want 100", got)
	}
	if got := s.Next(); got != 101 {
		t.Errorf("Next() = %d, want 101", got)
	}
}

// --- WAL line parsing tests ---

func TestParseWALLineSequenced(t *testing.T) {
	seq, sql := ParseWALLine("42 INSERT INTO users (id) VALUES (1);")
	if seq != 42 {
		t.Errorf("seq = %d, want 42", seq)
	}
	if sql != "INSERT INTO users (id) VALUES (1);" {
		t.Errorf("sql = %q, want %q", sql, "INSERT INTO users (id) VALUES (1);")
	}
}

func TestParseWALLineOldFormat(t *testing.T) {
	seq, sql := ParseWALLine("INSERT INTO users (id) VALUES (1);")
	if seq != 0 {
		t.Errorf("seq = %d, want 0", seq)
	}
	if sql != "INSERT INTO users (id) VALUES (1);" {
		t.Errorf("sql = %q", sql)
	}
}

func TestParseWALLineEmpty(t *testing.T) {
	seq, sql := ParseWALLine("")
	if seq != 0 || sql != "" {
		t.Errorf("seq=%d sql=%q, want 0 and empty", seq, sql)
	}
}

func TestFormatWALLine(t *testing.T) {
	line := FormatWALLine(42, "INSERT INTO users (id) VALUES (1);")
	if line != "42 INSERT INTO users (id) VALUES (1);" {
		t.Errorf("FormatWALLine = %q", line)
	}
}

func TestParseFormatRoundTrip(t *testing.T) {
	original := "CREATE TABLE foo (id INT PRIMARY KEY);"
	line := FormatWALLine(99, original)
	seq, sql := ParseWALLine(line)
	if seq != 99 || sql != original {
		t.Errorf("round trip failed: seq=%d sql=%q", seq, sql)
	}
}

// --- LastSequenceFromFile tests ---

func TestLastSequenceFromFileEmpty(t *testing.T) {
	dir := t.TempDir()
	walPath := filepath.Join(dir, "wal.log")
	os.WriteFile(walPath, []byte(""), 0600)

	if got := LastSequenceFromFile(walPath); got != 0 {
		t.Errorf("LastSequenceFromFile empty = %d, want 0", got)
	}
}

func TestLastSequenceFromFileNonExistent(t *testing.T) {
	if got := LastSequenceFromFile("/nonexistent/wal.log"); got != 0 {
		t.Errorf("LastSequenceFromFile nonexistent = %d, want 0", got)
	}
}

func TestLastSequenceFromFileSequenced(t *testing.T) {
	dir := t.TempDir()
	walPath := filepath.Join(dir, "wal.log")
	content := "1 CREATE TABLE users (id INT PRIMARY KEY);\n" +
		"2 INSERT INTO users (id) VALUES (1);\n" +
		"3 INSERT INTO users (id) VALUES (2);\n"
	os.WriteFile(walPath, []byte(content), 0600)

	if got := LastSequenceFromFile(walPath); got != 3 {
		t.Errorf("LastSequenceFromFile = %d, want 3", got)
	}
}

func TestLastSequenceFromFileOldFormat(t *testing.T) {
	dir := t.TempDir()
	walPath := filepath.Join(dir, "wal.log")
	content := "CREATE TABLE users (id INT PRIMARY KEY);\nINSERT INTO users (id) VALUES (1);\n"
	os.WriteFile(walPath, []byte(content), 0600)

	if got := LastSequenceFromFile(walPath); got != 0 {
		t.Errorf("LastSequenceFromFile old format = %d, want 0", got)
	}
}

func TestLastSequenceFromFileMixed(t *testing.T) {
	dir := t.TempDir()
	walPath := filepath.Join(dir, "wal.log")
	// Old format lines followed by sequenced lines
	content := "CREATE TABLE users (id INT PRIMARY KEY);\n" +
		"10 INSERT INTO users (id) VALUES (1);\n" +
		"20 INSERT INTO users (id) VALUES (2);\n"
	os.WriteFile(walPath, []byte(content), 0600)

	if got := LastSequenceFromFile(walPath); got != 20 {
		t.Errorf("LastSequenceFromFile mixed = %d, want 20", got)
	}
}

// --- IsValidWALLine tests ---

func TestIsValidWALLine(t *testing.T) {
	if !IsValidWALLine("INSERT INTO users VALUES (1, 'alice');") {
		t.Error("valid line reported as invalid")
	}
	if IsValidWALLine("bad\x00line") {
		t.Error("line with null byte reported as valid")
	}
}
