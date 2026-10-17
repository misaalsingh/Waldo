package replication

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ParseWALLine parses a sequenced WAL line into its sequence number and SQL.
// Format: "<sequence> <sql>"
// If the line doesn't start with a digit+space (old format), returns seq=0 and the full line as SQL.
func ParseWALLine(line string) (seq uint64, sql string) {
	idx := strings.IndexByte(line, ' ')
	if idx < 1 {
		return 0, line
	}

	prefix := line[:idx]
	n, err := strconv.ParseUint(prefix, 10, 64)
	if err != nil {
		// Not a sequenced line — treat as old-format raw SQL
		return 0, line
	}

	return n, line[idx+1:]
}

// FormatWALLine formats a sequence number and SQL into a sequenced WAL line.
func FormatWALLine(seq uint64, sql string) string {
	return fmt.Sprintf("%d %s", seq, sql)
}

// LastSequenceFromFile scans a WAL file and returns the highest sequence number found.
// Returns 0 if the file doesn't exist or contains no sequenced entries.
func LastSequenceFromFile(walPath string) uint64 {
	f, err := os.Open(walPath)
	if err != nil {
		return 0
	}
	defer f.Close()

	var maxSeq uint64
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "--") {
			continue
		}
		seq, _ := ParseWALLine(line)
		if seq > maxSeq {
			maxSeq = seq
		}
	}
	return maxSeq
}

// IsValidWALLine checks if a line is valid UTF-8 and contains no null bytes.
func IsValidWALLine(line string) bool {
	if strings.ContainsRune(line, 0) {
		return false
	}
	return utf8.ValidString(line)
}
