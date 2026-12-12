package logparse

import (
	"errors"
	"testing"
	"time"
)

func TestParseLine(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr error
		check   func(t *testing.T, rec LogRecord)
	}{
		{
			name:  "valid system event log without error field",
			input: `{"time":"2026-12-05T17:34:58.1568405+09:00","level":"INFO","msg":"Server started","version":"dev"}`,
			check: func(t *testing.T, rec LogRecord) {
				sys, ok := rec.(SystemEventLog)
				if !ok {
					t.Fatalf("expected SystemEventLog, got %T", rec)
				}
				if sys.Level != Info || sys.Msg != "Server started" || sys.Err != nil {
					t.Errorf("unexpected record: %+v", sys)
				}
				wantTime, _ := time.Parse(time.RFC3339, "2026-12-05T17:34:58.1568405+09:00")
				if !rec.ParsedTime().Equal(wantTime) {
					t.Errorf("ParsedTime() = %v, want %v", rec.ParsedTime(), wantTime)
				}
			},
		},
		{
			name:  "valid system event log with empty error string",
			input: `{"time":"2026-12-05T17:34:58.1568405+09:00","level":"WARN","msg":"mode warning","error":""}`,
			check: func(t *testing.T, rec LogRecord) {
				sys, ok := rec.(SystemEventLog)
				if !ok {
					t.Fatalf("expected SystemEventLog, got %T", rec)
				}
				if sys.Err == nil || *sys.Err != "" {
					t.Errorf("expected non-nil empty error pointer, got %v", sys.Err)
				}
			},
		},
		{
			name:  "valid system event log with error message",
			input: `{"time":"2026-12-05T17:34:58.1568405+09:00","level":"ERROR","msg":"panic recovered","error":"runtime error: index out of range"}`,
			check: func(t *testing.T, rec LogRecord) {
				sys, ok := rec.(SystemEventLog)
				if !ok {
					t.Fatalf("expected SystemEventLog, got %T", rec)
				}
				if sys.Err == nil || *sys.Err != "runtime error: index out of range" {
					t.Errorf("expected error message preserved, got %v", sys.Err)
				}
			},
		},
		{
			name:  "valid http request log without error field",
			input: `{"time":"2026-12-05T17:35:19.5231876+09:00","level":"INFO","msg":"http request","method":"GET","path":"/","status":200}`,
			check: func(t *testing.T, rec LogRecord) {
				httpRec, ok := rec.(HTTPRequestLog)
				if !ok {
					t.Fatalf("expected HttpRequestLog, got %T", rec)
				}
				if httpRec.Err != nil || httpRec.DurationMs != nil {
					t.Errorf("expected nil optional pointers, got err=%v duration=%v", httpRec.Err, httpRec.DurationMs)
				}
				wantTime, _ := time.Parse(time.RFC3339, "2026-12-05T17:35:19.5231876+09:00")
				if !rec.ParsedTime().Equal(wantTime) {
					t.Errorf("ParsedTime() = %v, want %v", rec.ParsedTime(), wantTime)
				}
			},
		},
		{
			name:  "valid http request log with empty error string",
			input: `{"time":"2026-12-05T17:35:19.5231876+09:00","level":"WARN","msg":"http request","method":"GET","path":"/","status":400,"error":""}`,
			check: func(t *testing.T, rec LogRecord) {
				httpRec, ok := rec.(HTTPRequestLog)
				if !ok {
					t.Fatalf("expected HttpRequestLog, got %T", rec)
				}
				if httpRec.Err == nil || *httpRec.Err != "" {
					t.Errorf("expected non-nil empty error pointer, got %v", httpRec.Err)
				}
			},
		},
		{
			name:  "valid http request log with optional fields",
			input: `{"time":"2026-12-05T17:35:19.5231876+09:00","level":"ERROR","msg":"http request","method":"GET","path":"/api/files?path=a","status":500,"duration_ms":0.6208,"remote":"127.0.0.1:3776","error":"open failed"}`,
			check: func(t *testing.T, rec LogRecord) {
				httpRec, ok := rec.(HTTPRequestLog)
				if !ok {
					t.Fatalf("expected HttpRequestLog, got %T", rec)
				}
				if httpRec.Status != 500 || httpRec.DurationMs == nil || *httpRec.DurationMs != 0.6208 || httpRec.Err == nil || *httpRec.Err != "open failed" {
					t.Errorf("unexpected http record: %+v", httpRec)
				}
			},
		},
		{
			name:  "valid panic recovered system event with http context fields",
			input: `{"time":"2026-12-05T17:34:58.1568405+09:00","level":"ERROR","msg":"panic recovered","error":"runtime error: index out of range","method":"GET","path":"/api/files","remote":"127.0.0.1:5000","stack":"goroutine 1 [running]:..."}`,
			check: func(t *testing.T, rec LogRecord) {
				sys, ok := rec.(SystemEventLog)
				if !ok {
					t.Fatalf("expected SystemEventLog, got %T", rec)
				}
				if sys.Msg != "panic recovered" || sys.Err == nil || *sys.Err != "runtime error: index out of range" {
					t.Errorf("unexpected panic recovered record: %+v", sys)
				}
				if sys.Method != "GET" || sys.Path != "/api/files" || sys.Remote != "127.0.0.1:5000" {
					t.Errorf("expected context fields preserved, got method=%q path=%q remote=%q", sys.Method, sys.Path, sys.Remote)
				}
			},
		},
		{
			name:  "valid download-zip log preserves valid string paths and ignores malformed elements",
			input: `{"time":"2026-12-05T17:35:19.5231876+09:00","level":"INFO","msg":"http request","method":"POST","path":"/api/download-zip","status":200,"paths":["/a.txt",123,null,"/b.txt"]}`,
			check: func(t *testing.T, rec LogRecord) {
				httpRec, ok := rec.(HTTPRequestLog)
				if !ok {
					t.Fatalf("expected HTTPRequestLog, got %T", rec)
				}
				if len(httpRec.Paths) != 2 || httpRec.Paths[0] != "/a.txt" || httpRec.Paths[1] != "/b.txt" {
					t.Errorf("expected valid string paths preserved, got %v", httpRec.Paths)
				}
			},
		},
		{
			name:  "valid download-zip log with non-array paths does not fail record",
			input: `{"time":"2026-12-05T17:35:19.5231876+09:00","level":"INFO","msg":"http request","method":"POST","path":"/api/download-zip","status":200,"paths":"not-an-array"}`,
			check: func(t *testing.T, rec LogRecord) {
				httpRec, ok := rec.(HTTPRequestLog)
				if !ok {
					t.Fatalf("expected HTTPRequestLog, got %T", rec)
				}
				if len(httpRec.Paths) != 0 {
					t.Errorf("expected empty paths slice for malformed paths, got %v", httpRec.Paths)
				}
			},
		},
		{
			name:    "syntax error - broken json",
			input:   `{"time":"2026-12-05T17:35:28+09:00","level":"INFO","msg":"broken"`,
			wantErr: ErrSyntax,
		},
		{
			name:    "schema error - valid json array",
			input:   `[1, 2, 3]`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - valid json string",
			input:   `"hello"`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - json null",
			input:   `null`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - missing required field",
			input:   `{"time":"2026-12-05T17:35:28+09:00","level":"INFO"}`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - invalid time",
			input:   `{"time":"not-a-time","level":"INFO","msg":"http request"}`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - unsupported level",
			input:   `{"time":"2026-12-05T17:35:28+09:00","level":"DEBUG","msg":"http request"}`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - partial http fields",
			input:   `{"time":"2026-12-05T17:35:28+09:00","level":"INFO","msg":"http request","method":"GET","path":"/"}`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - status out of range",
			input:   `{"time":"2026-12-05T17:35:28+09:00","level":"INFO","msg":"http request","method":"GET","path":"/","status":999}`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - negative duration",
			input:   `{"time":"2026-12-05T17:35:28+09:00","level":"INFO","msg":"http request","method":"GET","path":"/","status":200,"duration_ms":-1.5}`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - null error in system event",
			input:   `{"time":"2026-12-05T17:35:28+09:00","level":"ERROR","msg":"panic recovered","error":null}`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - non-string error in system event",
			input:   `{"time":"2026-12-05T17:35:28+09:00","level":"ERROR","msg":"panic recovered","error":123}`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - null error in http log",
			input:   `{"time":"2026-12-05T17:35:28+09:00","level":"INFO","msg":"http request","method":"GET","path":"/","status":200,"error":null}`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - non-string error in http log",
			input:   `{"time":"2026-12-05T17:35:28+09:00","level":"INFO","msg":"http request","method":"GET","path":"/","status":200,"error":{"reason":"fail"}}`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - non-string method in system event",
			input:   `{"time":"2026-12-05T17:35:28+09:00","level":"ERROR","msg":"panic recovered","method":123}`,
			wantErr: ErrSchema,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec, err := ParseLine([]byte(tc.input))
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("expected error %v, got %v", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.check != nil {
				tc.check(t, rec)
			}
		})
	}
}
