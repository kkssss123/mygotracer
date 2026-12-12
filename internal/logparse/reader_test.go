package logparse

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type failingReader struct {
	data string
	read bool
	err  error
}

func (f *failingReader) Read(p []byte) (int, error) {
	if !f.read {
		f.read = true
		n := copy(p, f.data)
		return n, nil
	}
	return 0, f.err
}

func TestReadStream(t *testing.T) {
	longMsg := strings.Repeat("a", 100*1024)

	tests := []struct {
		name             string
		input            string
		wantTotalLines   int
		wantRecords      int
		wantHTTPRequests int
		wantSyntaxErrors int
		wantSchemaErrors int
		wantSyntaxLines  []int
		wantSchemaLines  []int
	}{
		{
			name:             "empty input",
			input:            "",
			wantTotalLines:   0,
			wantRecords:      0,
			wantHTTPRequests: 0,
			wantSyntaxErrors: 0,
			wantSchemaErrors: 0,
		},
		{
			name:             "only blank lines and whitespace",
			input:            "\n   \r\n\t\n",
			wantTotalLines:   3,
			wantRecords:      0,
			wantHTTPRequests: 0,
			wantSyntaxErrors: 0,
			wantSchemaErrors: 0,
		},
		{
			name: "blank lines preserve physical line numbers",
			input: "" +
				`{"time":"2026-12-05T17:34:58+09:00","level":"INFO","msg":"line 1"}` + "\n" +
				"\n" +
				"   \r\n" +
				`{"time":"2026-12-05T17:34:59+09:00","level":"INFO","msg":"broken"` + "\n" +
				`{"time":"2026-12-05T17:35:00+09:00","level":"INFO","msg":"line 5"}` + "\n",
			wantTotalLines:   5,
			wantRecords:      2,
			wantHTTPRequests: 0,
			wantSyntaxErrors: 1,
			wantSchemaErrors: 0,
			wantSyntaxLines:  []int{4},
		},
		{
			name:             "last valid line without trailing newline",
			input:            `{"time":"2026-12-05T17:34:58+09:00","level":"INFO","msg":"no newline"}`,
			wantTotalLines:   1,
			wantRecords:      1,
			wantHTTPRequests: 0,
			wantSyntaxErrors: 0,
			wantSchemaErrors: 0,
		},
		{
			name: "last invalid line without trailing newline",
			input: "" +
				`{"time":"2026-12-05T17:34:58+09:00","level":"INFO","msg":"ok"}` + "\n" +
				`{"time":"2026-12-05T17:34:59+09:00","level":"INFO","msg":"http request","method":"GET","path":"/","status":999}`,
			wantTotalLines:   2,
			wantRecords:      1,
			wantHTTPRequests: 0,
			wantSyntaxErrors: 0,
			wantSchemaErrors: 1,
			wantSchemaLines:  []int{2},
		},
		{
			name:             "long line exceeding 64KB scanner limit",
			input:            `{"time":"2026-12-05T17:34:58+09:00","level":"INFO","msg":"` + longMsg + `"}` + "\n",
			wantTotalLines:   1,
			wantRecords:      1,
			wantHTTPRequests: 0,
			wantSyntaxErrors: 0,
			wantSchemaErrors: 0,
		},
		{
			name: "mixed syntax and schema errors continue streaming",
			input: "" +
				`{"time":"2026-12-05T17:34:58+09:00","level":"INFO","msg":"first"}` + "\n" +
				`{"broken"` + "\n" +
				`[1,2,3]` + "\n" +
				`{"time":"2026-12-05T17:34:59+09:00","level":"WARN","msg":"http request","method":"GET","path":"/a","status":404}` + "\n",
			wantTotalLines:   4,
			wantRecords:      2,
			wantHTTPRequests: 1,
			wantSyntaxErrors: 1,
			wantSchemaErrors: 1,
			wantSyntaxLines:  []int{2},
			wantSchemaLines:  []int{3},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotRecords []LogRecord
			summary, err := ReadStream(strings.NewReader(tc.input), func(rec LogRecord) error {
				gotRecords = append(gotRecords, rec)
				return nil
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if summary.TotalLines != tc.wantTotalLines {
				t.Errorf("TotalLines = %d, want %d", summary.TotalLines, tc.wantTotalLines)
			}
			if len(gotRecords) != tc.wantRecords || summary.ValidRecords != tc.wantRecords {
				t.Errorf("Records = (callback %d, summary %d), want %d", len(gotRecords), summary.ValidRecords, tc.wantRecords)
			}
			if summary.HTTPRequests != tc.wantHTTPRequests {
				t.Errorf("HTTPRequests = %d, want %d", summary.HTTPRequests, tc.wantHTTPRequests)
			}
			if summary.SyntaxErrors != tc.wantSyntaxErrors {
				t.Errorf("SyntaxErrors = %d, want %d", summary.SyntaxErrors, tc.wantSyntaxErrors)
			}
			if summary.SchemaErrors != tc.wantSchemaErrors {
				t.Errorf("SchemaErrors = %d, want %d", summary.SchemaErrors, tc.wantSchemaErrors)
			}
			if !slices.Equal(summary.SyntaxErrorLines, tc.wantSyntaxLines) {
				t.Errorf("SyntaxErrorLines = %v, want %v", summary.SyntaxErrorLines, tc.wantSyntaxLines)
			}
			if !slices.Equal(summary.SchemaErrorLines, tc.wantSchemaLines) {
				t.Errorf("SchemaErrorLines = %v, want %v", summary.SchemaErrorLines, tc.wantSchemaLines)
			}
		})
	}
}

func TestReadStream_ErrorLineCap(t *testing.T) {
	var b strings.Builder
	var wantSyntaxLines []int
	var wantSchemaLines []int

	lineNum := 0
	for range 25 {
		lineNum++
		b.WriteString(`{"broken"` + "\n")
		if len(wantSyntaxLines) < MaxRecordedErrorLines {
			wantSyntaxLines = append(wantSyntaxLines, lineNum)
		}
	}
	for range 25 {
		lineNum++
		b.WriteString(`{"time":"2026-12-05T17:34:58+09:00","level":"INFO","msg":"http request","method":"GET","path":"/","status":999}` + "\n")
		if len(wantSchemaLines) < MaxRecordedErrorLines {
			wantSchemaLines = append(wantSchemaLines, lineNum)
		}
	}

	summary, err := ReadStream(strings.NewReader(b.String()), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if summary.SyntaxErrors != 25 || summary.SchemaErrors != 25 {
		t.Fatalf("total errors = (syntax %d, schema %d), want (25, 25)", summary.SyntaxErrors, summary.SchemaErrors)
	}
	if !slices.Equal(summary.SyntaxErrorLines, wantSyntaxLines) {
		t.Errorf("SyntaxErrorLines = %v, want %v", summary.SyntaxErrorLines, wantSyntaxLines)
	}
	if !slices.Equal(summary.SchemaErrorLines, wantSchemaLines) {
		t.Errorf("SchemaErrorLines = %v, want %v", summary.SchemaErrorLines, wantSchemaLines)
	}
}

func TestReadStream_CallbackOrderAndAbort(t *testing.T) {
	input := "" +
		`{"time":"2026-12-05T17:34:58+09:00","level":"INFO","msg":"first"}` + "\n" +
		`{"time":"2026-12-05T17:34:59+09:00","level":"INFO","msg":"second"}` + "\n" +
		`{"time":"2026-12-05T17:35:00+09:00","level":"INFO","msg":"third"}` + "\n"

	stopErr := errors.New("stdout broken pipe")
	var seen []string

	summary, err := ReadStream(strings.NewReader(input), func(rec LogRecord) error {
		seen = append(seen, rec.Message())
		if len(seen) == 2 {
			return stopErr
		}
		return nil
	})

	if !errors.Is(err, stopErr) {
		t.Fatalf("expected error %v, got %v", stopErr, err)
	}
	if !slices.Equal(seen, []string{"first", "second"}) {
		t.Errorf("seen messages = %v, want [first second]", seen)
	}
	if summary.ValidRecords != 2 {
		t.Errorf("partial summary ValidRecords = %d, want 2", summary.ValidRecords)
	}
}

func TestReadStream_IOErrorPreservesPartialSummary(t *testing.T) {
	boom := errors.New("disk read failure")
	r := &failingReader{
		data: `{"time":"2026-12-05T17:34:58+09:00","level":"INFO","msg":"partial"}` + "\n" + `{"broken"` + "\n",
		err:  boom,
	}

	summary, err := ReadStream(r, nil)
	if !errors.Is(err, boom) {
		t.Fatalf("expected error %v, got %v", boom, err)
	}
	if summary.ValidRecords != 1 || summary.SyntaxErrors != 1 {
		t.Errorf("partial summary = %+v, want ValidRecords=1, SyntaxErrors=1", summary)
	}
	if !slices.Equal(summary.SyntaxErrorLines, []int{2}) {
		t.Errorf("SyntaxErrorLines = %v, want [2]", summary.SyntaxErrorLines)
	}
}

func TestReadStream_SampleLogFile(t *testing.T) {
	f, err := os.Open(filepath.Join("..", "..", "testdata", "sample.log"))
	if err != nil {
		t.Fatalf("failed to open sample.log: %v", err)
	}
	defer f.Close()

	var streamedCount int
	summary, err := ReadStream(f, func(rec LogRecord) error {
		streamedCount++
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected ReadStream error: %v", err)
	}

	if summary.TotalLines != 24 {
		t.Errorf("TotalLines = %d, want 24", summary.TotalLines)
	}
	if streamedCount != 18 || summary.ValidRecords != 18 {
		t.Errorf("Records = (streamed %d, summary %d), want 18", streamedCount, summary.ValidRecords)
	}
	if summary.HTTPRequests != 15 {
		t.Errorf("HTTPRequests = %d, want 15", summary.HTTPRequests)
	}
	if summary.SyntaxErrors != 1 {
		t.Errorf("SyntaxErrors = %d, want 1", summary.SyntaxErrors)
	}
	if !slices.Equal(summary.SyntaxErrorLines, []int{16}) {
		t.Errorf("SyntaxErrorLines = %v, want [16]", summary.SyntaxErrorLines)
	}
	if summary.SchemaErrors != 4 {
		t.Errorf("SchemaErrors = %d, want 4", summary.SchemaErrors)
	}
	if !slices.Equal(summary.SchemaErrorLines, []int{17, 18, 19, 20}) {
		t.Errorf("SchemaErrorLines = %v, want [17 18 19 20]", summary.SchemaErrorLines)
	}
}
