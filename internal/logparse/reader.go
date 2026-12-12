package logparse

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

const MaxRecordedErrorLines = 20

type StreamSummary struct {
	TotalLines       int
	ValidRecords     int
	HTTPRequests     int
	SyntaxErrors     int
	SchemaErrors     int
	SyntaxErrorLines []int
	SchemaErrorLines []int
}

func (s *StreamSummary) recordError(lineNum int, err error) {
	switch {
	case errors.Is(err, ErrSyntax):
		if s.SyntaxErrors < MaxRecordedErrorLines {
			s.SyntaxErrorLines = append(s.SyntaxErrorLines, lineNum)
		}
		s.SyntaxErrors++
	case errors.Is(err, ErrSchema):
		if s.SchemaErrors < MaxRecordedErrorLines {
			s.SchemaErrorLines = append(s.SchemaErrorLines, lineNum)
		}
		s.SchemaErrors++
	}
}

func ReadStream(r io.Reader, onRecord func(LogRecord) error) (StreamSummary, error) {
	var summary StreamSummary

	br := bufio.NewReader(r)
	for i := 1; ; i++ {
		line, readErr := br.ReadBytes('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return summary, readErr
		}
		if len(line) == 0 && errors.Is(readErr, io.EOF) {
			break
		}
		summary.TotalLines++

		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			rec, parseErr := ParseLine(trimmed)
			if parseErr != nil {
				summary.recordError(i, parseErr)
			} else {
				summary.ValidRecords++
				if _, isHTTP := rec.(HTTPRequestLog); isHTTP {
					summary.HTTPRequests++
				}
				if onRecord != nil {
					if err := onRecord(rec); err != nil {
						return summary, err
					}
				}
			}
		}

		if errors.Is(readErr, io.EOF) {
			break
		}
	}
	return summary, nil
}
