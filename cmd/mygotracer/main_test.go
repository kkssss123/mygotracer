package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kkssss123/mygotracer/internal/logparse"
)

func TestRun_ValidStdinAndPathDecoding_NoANSI(t *testing.T) {
	input := `{"time":"2026-12-05T17:34:58+09:00","level":"INFO","msg":"http request","method":"GET","path":"/api/files?path=%ED%95%9C%EA%B8%80%20%ED%8C%8C%EC%9D%BC.txt","status":200,"duration_ms":1.23,"remote":"127.0.0.1:5000"}` + "\n"

	var stdout, stderr bytes.Buffer
	code := run([]string{"-"}, strings.NewReader(input), &stdout, &stderr)

	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("expected empty stderr, got %q", stderr.String())
	}
	out := stdout.String()
	if strings.Contains(out, "\033[") {
		t.Errorf("expected no ANSI codes on non-TTY stdout, got %q", out)
	}
	if !strings.Contains(out, "/api/files?path=한글 파일.txt") {
		t.Errorf("expected decoded path in stdout, got %q", out)
	}
}

func TestRun_OmittedSummaryAndSampleFile(t *testing.T) {
	var input strings.Builder
	for range 25 {
		input.WriteString(`{"broken"` + "\n")
	}
	input.WriteString(`{"time":"2026-12-05T17:34:58+09:00","level":"INFO","msg":"ok"}` + "\n")

	var stdout, stderr bytes.Buffer
	code := run([]string{"-"}, strings.NewReader(input.String()), &stdout, &stderr)

	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "- syntax error lines:") || !strings.Contains(stderr.String(), "(+5 more)") {
		t.Errorf("unexpected omitted summary in stderr: %q", stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	samplePath := filepath.Join("..", "..", "testdata", "sample.log")
	code = run([]string{samplePath}, strings.NewReader(""), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("sample.log exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "valid=18 syntax_errors=1 schema_errors=4") {
		t.Errorf("unexpected sample.log summary: %q", stderr.String())
	}
}

func TestWriteRecord_ColorAndEmptyError(t *testing.T) {
	render := func(rec logparse.LogRecord, useColor bool) string {
		t.Helper()
		var buf strings.Builder
		if err := writeRecord(&buf, rec, useColor); err != nil {
			t.Fatalf("writeRecord failed: %v", err)
		}
		return buf.String()
	}

	rec := logparse.HTTPRequestLog{
		RawTime: "2026-12-05T17:34:58+09:00",
		Level:   logparse.Error,
		Method:  "GET",
		Path:    "/",
		Status:  500,
		Remote:  "127.0.0.1:8080",
		Err:     new("open failed"),
	}

	plain := render(rec, false)
	if strings.Contains(plain, "\033[") {
		t.Errorf("plain output should not contain ANSI codes: %q", plain)
	}

	colored := render(rec, true)
	if !strings.Contains(colored, gray) {
		t.Errorf("colored output should contain gray timestamp/remote: %q", colored)
	}
	if !strings.Contains(colored, boldRed+"└─Error:") {
		t.Errorf("colored output should contain boldRed error line: %q", colored)
	}

	sysEmptyErr := logparse.SystemEventLog{
		RawTime: "2026-12-05T17:34:58+09:00",
		Level:   logparse.Error,
		Msg:     "panic recovered",
		Err:     new(""),
	}
	sysOut := render(sysEmptyErr, false)
	if !strings.Contains(sysOut, `└─Error: ""`) {
		t.Errorf("expected empty error label to be rendered, got %q", sysOut)
	}
}

func TestRun_ErrorCases(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{
			name:       "missing input argument",
			args:       nil,
			wantCode:   2,
			wantStderr: "Usage: mygotracer",
		},
		{
			name:       "too many positional arguments",
			args:       []string{"a.log", "b.log"},
			wantCode:   2,
			wantStderr: "Usage: mygotracer",
		},
		{
			name:       "flag placed after input file",
			args:       []string{"-", "--errors-only"},
			wantCode:   2,
			wantStderr: "Usage: mygotracer",
		},
		{
			name:       "unknown flag",
			args:       []string{"--unknown", "-"},
			wantCode:   2,
			wantStderr: "Usage: mygotracer",
		},
		{
			name:       "duplicate level flag",
			args:       []string{"--level", "INFO", "--level", "WARN", "-"},
			wantCode:   2,
			wantStderr: "duplicate --level",
		},
		{
			name:       "duplicate errors-only flag",
			args:       []string{"--errors-only", "--errors-only", "-"},
			wantCode:   2,
			wantStderr: "duplicate --errors-only",
		},
		{
			name:       "duplicate seen-file flag",
			args:       []string{"--seen-file", "seen.txt", "--seen-file", "seen.txt", "-"},
			wantCode:   2,
			wantStderr: "duplicate --seen-file",
		},
		{
			name:       "duplicate since flag",
			args:       []string{"--since", "2026-12-05T17:34:58+09:00", "--since", "2026-12-05T17:34:58+09:00", "-"},
			wantCode:   2,
			wantStderr: "duplicate --since",
		},
		{
			name:       "duplicate summary flag",
			args:       []string{"--summary", "--summary", "-"},
			wantCode:   2,
			wantStderr: "duplicate --summary",
		},
		{
			name:       "invalid level value",
			args:       []string{"--level", "DEBUG", "-"},
			wantCode:   2,
			wantStderr: "unsupported level",
		},
		{
			name:       "status out of range",
			args:       []string{"--status", "99", "-"},
			wantCode:   2,
			wantStderr: "invalid status",
		},
		{
			name:       "negative slow threshold",
			args:       []string{"--slow", "-1", "-"},
			wantCode:   2,
			wantStderr: "invalid slow",
		},
		{
			name:       "NaN slow threshold",
			args:       []string{"--slow", "NaN", "-"},
			wantCode:   2,
			wantStderr: "invalid slow",
		},
		{
			name:       "usage error checked before opening missing file",
			args:       []string{"--status", "999", "non_existent_file.log"},
			wantCode:   2,
			wantStderr: "Usage: mygotracer",
		},
		{
			name:       "missing input file",
			args:       []string{"non_existent_file.log"},
			wantCode:   1,
			wantStderr: "open file:",
		},
		{
			name:       "help flag outputs usage to stdout",
			args:       []string{"--help"},
			wantCode:   0,
			wantStdout: "Usage: mygotracer",
		},
		{
			name:       "seen-file without summary",
			args:       []string{"--seen-file", "seen.txt", "-"},
			wantCode:   2,
			wantStderr: "--seen-file requires --summary",
		},
		{
			name:       "invalid since timestamp",
			args:       []string{"--since", "not-a-time", "-"},
			wantCode:   2,
			wantStderr: "for flag -since",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(tc.args, strings.NewReader(""), &stdout, &stderr)
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (stderr: %q)", code, tc.wantCode, stderr.String())
			}
			if tc.wantStdout != "" && !strings.Contains(stdout.String(), tc.wantStdout) {
				t.Errorf("stdout = %q, want substring %q", stdout.String(), tc.wantStdout)
			}
			if tc.wantStderr != "" && !strings.Contains(stderr.String(), tc.wantStderr) {
				t.Errorf("stderr = %q, want substring %q", stderr.String(), tc.wantStderr)
			}
		})
	}
}

func TestRun_FilterOptions(t *testing.T) {
	input := "" +
		`{"time":"2026-12-06T10:00:00+09:00","level":"INFO","msg":"Server started"}` + "\n" +
		`{"time":"2026-12-06T10:00:01+09:00","level":"INFO","msg":"http request","method":"GET","path":"/api/files?path=%ED%95%9C%EA%B8%80.txt","status":200,"duration_ms":12.5}` + "\n" +
		`{"time":"2026-12-06T10:00:02+09:00","level":"WARN","msg":"http request","method":"GET","path":"/api/files?path=%ED%95%9C%EA%B8%80.txt","status":404,"duration_ms":120.0,"error":""}` + "\n" +
		`{"time":"2026-12-06T10:00:03+09:00","level":"ERROR","msg":"panic recovered","error":"boom","method":"GET","path":"/api/files"}` + "\n" +
		`{"broken"` + "\n"

	var stdout, stderr bytes.Buffer
	code := run(
		[]string{"--level", "warn", "--status", "404", "--path", "한글", "--errors-only", "--slow", "100", "-"},
		strings.NewReader(input),
		&stdout,
		&stderr,
	)

	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (due to syntax error on line 5)", code)
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "404") || !strings.Contains(lines[1], `└─Error: ""`) {
		t.Fatalf("unexpected filtered stdout: %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "valid=4 syntax_errors=1 schema_errors=0") {
		t.Errorf("summary should count all valid records regardless of filter, got %q", stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	samplePath := filepath.Join("..", "..", "testdata", "sample.log")
	code = run([]string{"--status", "418", samplePath}, strings.NewReader(""), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("sample.log exit code = %d, want 1", code)
	}
	if stdout.Len() != 0 {
		t.Errorf("expected no output for unmatched status 418, got %q", stdout.String())
	}
}

func TestRun_SinceAndSummarySalt(t *testing.T) {
	input := "" +
		`{"time":"2026-12-06T10:00:00+09:00","level":"INFO","msg":"before"}` + "\n" +
		`{"time":"2026-12-06T10:00:01+09:00","level":"INFO","msg":"at-boundary"}` + "\n" +
		`{"time":"2026-12-06T10:00:02+09:00","level":"INFO","msg":"after"}` + "\n"

	t.Run("normal mode filters with --since including exact boundary", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run([]string{"--since", "2026-12-06T10:00:01+09:00", "-"}, strings.NewReader(input), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0 (stderr: %q)", code, stderr.String())
		}
		out := stdout.String()
		if strings.Contains(out, "before") {
			t.Errorf("expected record before --since to be excluded, got %q", out)
		}
		if !strings.Contains(out, "at-boundary") || !strings.Contains(out, "after") {
			t.Errorf("expected boundary and later records to be included, got %q", out)
		}
	})

	t.Run("summary fails with exit 1 when MYGOTRACER_IP_SALT is missing", func(t *testing.T) {
		t.Setenv("MYGOTRACER_IP_SALT", "")
		var stdout, stderr bytes.Buffer
		code := run([]string{"--summary", "-"}, strings.NewReader(input), &stdout, &stderr)
		if code != 1 {
			t.Fatalf("exit code = %d, want 1 (stderr: %q)", code, stderr.String())
		}
		if !strings.Contains(stderr.String(), "MYGOTRACER_IP_SALT") {
			t.Errorf("expected salt error message, got %q", stderr.String())
		}
	})

	t.Run("summary fails with exit 1 when MYGOTRACER_OPERATOR_IPS has invalid IP", func(t *testing.T) {
		t.Setenv("MYGOTRACER_IP_SALT", "salt")
		t.Setenv("MYGOTRACER_OPERATOR_IPS", "192.168.12.34, not-an-ip")
		var stdout, stderr bytes.Buffer
		code := run([]string{"--summary", "--seen-file", "seen.txt", "-"}, strings.NewReader(input), &stdout, &stderr)
		if code != 1 {
			t.Fatalf("exit code = %d, want 1 (stderr: %q)", code, stderr.String())
		}
		if !strings.Contains(stderr.String(), "invalid operator IP") {
			t.Errorf("expected seen error message, got %q", stderr.String())
		}
	})
}
