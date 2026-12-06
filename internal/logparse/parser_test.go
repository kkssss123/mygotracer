package logparse

import (
	"errors"
	"testing"
)

func TestParseLine(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr error
		check   func(t *testing.T, rec LogRecord)
	}{
		{
			name:  "valid system event log with unknown fields",
			input: `{"time":"2026-12-05T17:34:58.1568405+09:00","level":"INFO","msg":"Server started","version":"dev"}`,
			check: func(t *testing.T, rec LogRecord) {
				sys, ok := rec.(SystemEventLog)
				if !ok {
					t.Fatalf("expected SystemEventLog, got %T", rec)
				}
				if sys.Level != Info || sys.Msg != "Server started" {
					t.Errorf("unexpected record: %+v", sys)
				}
			},
		},
		{
			name:  "valid http request log with optional fields",
			input: `{"time":"2026-12-05T17:35:19.5231876+09:00","level":"ERROR","msg":"http request","method":"GET","path":"/api/files?path=a","status":500,"duration_ms":0.6208,"remote":"127.0.0.1:3776","error":"open failed"}`,
			check: func(t *testing.T, rec LogRecord) {
				httpRec, ok := rec.(HttpRequestLog)
				if !ok {
					t.Fatalf("expected HttpRequestLog, got %T", rec)
				}
				if httpRec.Status != 500 || httpRec.DurationMs == nil || *httpRec.DurationMs != 0.6208 || httpRec.Err != "open failed" {
					t.Errorf("unexpected http record: %+v", httpRec)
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
			input:   `{"time":"not-a-time","level":"INFO","msg":"hi"}`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - unsupported level",
			input:   `{"time":"2026-12-05T17:35:28+09:00","level":"DEBUG","msg":"hi"}`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - partial http fields",
			input:   `{"time":"2026-12-05T17:35:28+09:00","level":"INFO","msg":"hi","method":"GET","path":"/"}`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - status out of range",
			input:   `{"time":"2026-12-05T17:35:28+09:00","level":"INFO","msg":"hi","method":"GET","path":"/","status":999}`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - negative duration",
			input:   `{"time":"2026-12-05T17:35:28+09:00","level":"INFO","msg":"hi","method":"GET","path":"/","status":200,"duration_ms":-1.5}`,
			wantErr: ErrSchema,
		},
		{
			name:    "schema error - null optional field",
			input:   `{"time":"2026-12-05T17:35:28+09:00","level":"INFO","msg":"hi","method":"GET","path":"/","status":200,"error":null}`,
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