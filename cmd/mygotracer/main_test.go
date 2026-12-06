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

func TestFormatRecord_ColorAndEmptyError(t *testing.T) {
	rec := logparse.HttpRequestLog{
		RawTime: "2026-12-05T17:34:58+09:00",
		Level:   logparse.Error,
		Method:  "GET",
		Path:    "/",
		Status:  500,
		Remote:  "127.0.0.1:8080",
		Err:     new("open failed"),
	}

	plain := formatRecord(rec, false)
	if strings.Contains(plain, "\033[") {
		t.Errorf("plain output should not contain ANSI codes: %q", plain)
	}

	colored := formatRecord(rec, true)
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
	sysOut := formatRecord(sysEmptyErr, false)
	if !strings.Contains(sysOut, `└─Error: ""`) {
		t.Errorf("expected empty error label to be rendered, got %q", sysOut)
	}
}

func TestRun_ErrorCases(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if code := run(nil, strings.NewReader(""), &stdout, &stderr); code != 2 {
		t.Errorf("missing args exit code = %d, want 2", code)
	}

	stderr.Reset()
	if code := run([]string{"non_existent_file.log"}, strings.NewReader(""), &stdout, &stderr); code != 1 {
		t.Errorf("missing file exit code = %d, want 1", code)
	}
}