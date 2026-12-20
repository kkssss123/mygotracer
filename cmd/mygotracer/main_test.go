package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kkssss123/mygotracer/internal/logparse"
	"github.com/kkssss123/mygotracer/internal/summary"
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

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(tt.args, strings.NewReader(""), &stdout, &stderr)
			if code != tt.wantCode {
				t.Fatalf("exit code = %d, want %d (stderr: %q)", code, tt.wantCode, stderr.String())
			}
			if tt.wantStdout != "" && !strings.Contains(stdout.String(), tt.wantStdout) {
				t.Errorf("stdout = %q, want substring %q", stdout.String(), tt.wantStdout)
			}
			if tt.wantStderr != "" && !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want substring %q", stderr.String(), tt.wantStderr)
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

func TestRun_SummaryAndExitPrecedence(t *testing.T) {
	const testSalt = "test-summary-salt"

	loginLine := `{"time":"2026-12-06T10:00:01+09:00","level":"INFO","msg":"http request","method":"POST","path":"/api/login","status":204,"duration_ms":5.0,"remote":"203.0.113.10:54321"}` + "\n"
	landingOnlyLine := `{"time":"2026-12-06T10:00:02+09:00","level":"INFO","msg":"http request","method":"GET","path":"/","status":200,"duration_ms":2.0,"remote":"203.0.113.20:54322"}` + "\n"
	serverErrLine := `{"time":"2026-12-06T10:00:03+09:00","level":"ERROR","msg":"http request","method":"GET","path":"/api/files","status":500,"duration_ms":10.0,"remote":"203.0.113.30:54323","error":"disk read failed"}` + "\n"
	brokenLine := `{"broken"` + "\n"

	t.Run("seen-file persists new normal session on clean EOF and returns exit 4 then 0", func(t *testing.T) {
		t.Setenv("MYGOTRACER_IP_SALT", testSalt)
		t.Setenv("MYGOTRACER_OPERATOR_IPS", "")

		seenPath := filepath.Join(t.TempDir(), "seen.txt")
		input := landingOnlyLine + loginLine

		var stdout, stderr bytes.Buffer
		code := run([]string{"--summary", "--seen-file", seenPath, "-"}, strings.NewReader(input), &stdout, &stderr)
		if code != 4 {
			t.Fatalf("first run exit code = %d, want 4 (stderr: %q)", code, stderr.String())
		}
		if strings.Contains(stdout.String(), "203.0.113.") {
			t.Errorf("raw IP must not appear in summary stdout: %q", stdout.String())
		}

		saved, err := summary.LoadSeen(seenPath)
		if err != nil {
			t.Fatalf("LoadSeen after first run failed: %v", err)
		}
		if len(saved) != 1 {
			t.Fatalf("saved seen count = %d, want 1 (GET / must not be registered)", len(saved))
		}

		stdout.Reset()
		stderr.Reset()
		code = run([]string{"--summary", "--seen-file", seenPath, "-"}, strings.NewReader(input), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("second run exit code = %d, want 0 (stderr: %q)", code, stderr.String())
		}
	})

	t.Run("seen-file is not created or updated when parse errors occur", func(t *testing.T) {
		t.Setenv("MYGOTRACER_IP_SALT", testSalt)
		t.Setenv("MYGOTRACER_OPERATOR_IPS", "")

		seenPath := filepath.Join(t.TempDir(), "seen.txt")
		input := loginLine + brokenLine

		var stdout, stderr bytes.Buffer
		code := run([]string{"--summary", "--seen-file", seenPath, "-"}, strings.NewReader(input), &stdout, &stderr)
		if code != 1 {
			t.Fatalf("exit code = %d, want 1 (stderr: %q)", code, stderr.String())
		}

		loaded, err := summary.LoadSeen(seenPath)
		if err != nil {
			t.Fatalf("LoadSeen failed: %v", err)
		}
		if len(loaded) != 0 {
			t.Errorf("expected seen-file not to be saved on parse error, got %d entries", len(loaded))
		}
	})

	t.Run("exit code precedence: 1 > 3 > 4 > 0", func(t *testing.T) {
		t.Setenv("MYGOTRACER_IP_SALT", testSalt)
		t.Setenv("MYGOTRACER_OPERATOR_IPS", "")

		seenPath3 := filepath.Join(t.TempDir(), "seen3.txt")
		var stdout, stderr bytes.Buffer
		code := run([]string{"--summary", "--seen-file", seenPath3, "-"}, strings.NewReader(loginLine+serverErrLine), &stdout, &stderr)
		if code != 3 {
			t.Fatalf("exit code = %d, want 3 when both incident and new session occur", code)
		}

		seenPath1 := filepath.Join(t.TempDir(), "seen1.txt")
		stdout.Reset()
		stderr.Reset()
		code = run([]string{"--summary", "--seen-file", seenPath1, "-"}, strings.NewReader(loginLine+serverErrLine+brokenLine), &stdout, &stderr)
		if code != 1 {
			t.Fatalf("exit code = %d, want 1 when parse error, incident, and new session occur", code)
		}
	})

	t.Run("without --seen-file, new normal session does not trigger exit 4", func(t *testing.T) {
		t.Setenv("MYGOTRACER_IP_SALT", testSalt)
		t.Setenv("MYGOTRACER_OPERATOR_IPS", "")

		var stdout, stderr bytes.Buffer
		code := run([]string{"--summary", "-"}, strings.NewReader(loginLine), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0 when --seen-file is omitted (stderr: %q)", code, stderr.String())
		}
	})
}

func TestRun_V2Summary(t *testing.T) {
	const (
		salt       = "mygo-v2-salt"
		operatorIP = "198.51.100.10"
	)

	logPath := filepath.Join("..", "..", "testdata", "v2_summary.log")

	t.Run("with --since boundary and --seen-file", func(t *testing.T) {
		t.Setenv("MYGOTRACER_IP_SALT", salt)
		t.Setenv("MYGOTRACER_OPERATOR_IPS", operatorIP)

		seenPath := filepath.Join(t.TempDir(), "seen.txt")
		var stdout, stderr bytes.Buffer

		code := run(
			[]string{"--summary", "--since", "2026-12-14T10:00:00+09:00", "--seen-file", seenPath, logPath},
			strings.NewReader(""),
			&stdout,
			&stderr,
		)
		if code != 3 {
			t.Fatalf("exit code = %d, want 3 (stderr: %q)", code, stderr.String())
		}

		out := stdout.String()

		for _, want := range []string{
			"Server status: stopped",
			"Total actionable incidents: 7",
			"Client-canceled 2xx errors (excluded from exit 3): 2",
			"panic recovered: 1",
			"abnormal restart: 0",
			"5xx response: 3",
			"streaming interruption: 2",
			"2xx error: 1",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("missing expected triage line %q in output:\n%s", want, out)
			}
		}

		for _, want := range []string{
			"Landing page (GET /): 2",                               // .21, .22
			"Login success (POST /api/login 204): 2",                // .21, .23
			"Directory browse (GET /api/entries, empty q): 2",       // .21, .24
			"File search (GET /api/entries, non-empty q): 2",        // .21, .60
			"File/media view (GET /api/files): 1",                   // .21
			"Multi-select ZIP download (POST /api/download-zip): 2", // .21, .36
			"1. demo/guide.pdf (3 requests)",
			"2. demo/chapter-01.cbz (2 requests)",
			"3. demo/chapter-02.cbz (2 requests)",
			"404 Not Found responses (excluded from exit 3): 4",
			"Failed login attempts (POST /api/login 401): 2",
			"TLS handshake errors: 2",
			"Unidentifiable remote addresses excluded: 4",
			"New normal session detection: enabled (new normal sessions registered: 5",
			"Exit status: 3 (actionable server incident detected)",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("missing expected metric %q in output:\n%s", want, out)
			}
		}

		for _, forbidden := range []string{
			salt,
			"198.51.100.",
			"203.0.113.",
			"192.0.2.",
			"10.0.0.1",
			"...(+3 more)",
		} {
			if strings.Contains(out, forbidden) {
				t.Errorf("output leaked forbidden string %q:\n%s", forbidden, out)
			}
		}

		saved, err := summary.LoadSeen(seenPath)
		if err != nil {
			t.Fatalf("LoadSeen failed: %v", err)
		}
		if len(saved) != 5 { // .21, .23, .24, .36, .60
			t.Errorf("saved seen count = %d, want 5", len(saved))
		}
	})

	t.Run("full range captures earlier abnormal restart", func(t *testing.T) {
		t.Setenv("MYGOTRACER_IP_SALT", salt)
		t.Setenv("MYGOTRACER_OPERATOR_IPS", operatorIP)

		var stdout, stderr bytes.Buffer
		code := run([]string{"--summary", logPath}, strings.NewReader(""), &stdout, &stderr)
		if code != 3 {
			t.Fatalf("exit code = %d, want 3 (stderr: %q)", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "abnormal restart: 1") {
			t.Errorf("expected abnormal restart: 1 in full range output:\n%s", stdout.String())
		}
	})

	t.Run("incident-free window returns exit 4 on new session then exit 0 on repeat", func(t *testing.T) {
		t.Setenv("MYGOTRACER_IP_SALT", salt)
		t.Setenv("MYGOTRACER_OPERATOR_IPS", operatorIP)

		seenPath := filepath.Join(t.TempDir(), "seen.txt")

		args := []string{"--summary", "--since", "2026-12-14T10:14:00+09:00", "--seen-file", seenPath, logPath}

		var stdout, stderr bytes.Buffer
		code := run(args, strings.NewReader(""), &stdout, &stderr)
		if code != 4 {
			t.Fatalf("first run exit code = %d, want 4 (stderr: %q)", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Exit status: 4 (new normal session registered)") {
			t.Errorf("expected exit 4 status line in output:\n%s", stdout.String())
		}

		stdout.Reset()
		stderr.Reset()
		code = run(args, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("second run exit code = %d, want 0 (stderr: %q)", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Exit status: 0") {
			t.Errorf("expected exit 0 status line in output:\n%s", stdout.String())
		}
	})
}
