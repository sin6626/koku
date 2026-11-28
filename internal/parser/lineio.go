package parser

import (
	"bufio"
	"errors"
	"io"
	"os"
)

// ReadCompleteLines opens path, seeks to offset, and invokes fn for every
// complete '\n'-terminated line from offset onward.
//
// If the file ends with an incomplete trailing line (no '\n'), fn is NOT
// called for that partial line and nextOffset stops right before it so a
// subsequent incremental scan will re-read it once complete.
func ReadCompleteLines(path string, offset int64, fn func(lineStart int64, line []byte) error) (nextOffset int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return offset, err
	}
	defer f.Close()

	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return offset, err
		}
	}

	br := bufio.NewReaderSize(f, 256*1024)
	pos := offset
	for {
		line, readErr := br.ReadBytes('\n')
		if len(line) > 0 {
			if line[len(line)-1] != '\n' {
				// Incomplete line at EOF (likely mid-write); do not advance pos.
				if errors.Is(readErr, io.EOF) {
					return pos, nil
				}
				return pos, readErr
			}
			lineStart := pos
			pos += int64(len(line))
			trimmed := line[:len(line)-1]
			if len(trimmed) > 0 && trimmed[len(trimmed)-1] == '\r' {
				trimmed = trimmed[:len(trimmed)-1]
			}
			if len(trimmed) > 0 {
				if cbErr := fn(lineStart, trimmed); cbErr != nil {
					return pos, cbErr
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return pos, nil
			}
			return pos, readErr
		}
	}
}
