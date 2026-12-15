package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/kkssss123/mygotracer/internal/logparse"
	"github.com/kkssss123/mygotracer/internal/summary"
	"golang.org/x/term"
)

const (
	reset   = "\033[0m"
	gray    = "\033[38;5;244m"
	red     = "\033[31m"
	boldRed = "\033[1;31m"
	green   = "\033[32m"
	yellow  = "\033[33m"
	cyan    = "\033[36m"
)

type cliConfig struct {
	input       string
	summary     bool
	seenFile    string
	ipSalt      string
	operatorIPs map[string]struct{}
	filter      logparse.Filter
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout io.Writer, stderr io.Writer) int {
	cfg, code, ok := parseArgs(args, stdout, stderr)
	if !ok {
		return code
	}

	var collector *summary.Collector
	var seen map[string]struct{}

	if cfg.summary {
		cfg.ipSalt = os.Getenv("MYGOTRACER_IP_SALT")
		if cfg.ipSalt == "" {
			fmt.Fprintf(stderr, "error: --summary requires MYGOTRACER_IP_SALT\n")
			return 1
		}

		hasher := summary.NewClientHasher(cfg.ipSalt)
		operatorIPs, err := summary.ParseOperatorIPs(os.Getenv("MYGOTRACER_OPERATOR_IPS"), hasher)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		cfg.operatorIPs = operatorIPs

		if cfg.seenFile != "" {
			seen, err = summary.LoadSeen(cfg.seenFile)
			if err != nil {
				fmt.Fprintf(stderr, "load seen file: %v\n", err)
				return 1
			}
		}

		collector = summary.NewCollector(hasher, cfg.operatorIPs, seen)
	}

	r := stdin
	if cfg.input != "-" {
		f, err := os.Open(cfg.input)
		if err != nil {
			fmt.Fprintf(stderr, "open file: %v\n", err)
			return 1
		}
		defer f.Close()
		r = f
	}

	useColor := isTerminal(stdout)
	bw := bufio.NewWriter(stdout)
	stats, err := logparse.ReadStream(r, func(rec logparse.LogRecord) error {
		matches := cfg.filter.Matches(rec)
		if cfg.summary {
			collector.Observe(rec, matches)
			return nil
		}
		if !matches {
			return nil
		}
		return writeRecord(bw, rec, useColor)
	})

	if err != nil {
		fmt.Fprintf(stderr, "stream error: %v\n", err)
		return 1
	}

	hasParseErrors := stats.SyntaxErrors > 0 || stats.SchemaErrors > 0
	if cfg.summary {
		if !hasParseErrors && cfg.seenFile != "" {
			if saveErr := summary.SaveSeen(cfg.seenFile, seen); saveErr != nil {
				fmt.Fprintf(stderr, "save seen file: %v\n", saveErr)
				return 1
			}
		}

		res := collector.Result()
		kst := time.FixedZone("KST", 9*60*60)
		if err := summary.WriteReport(bw, stats, res, cfg.seenFile != "", time.Now().In(kst)); err != nil {
			fmt.Fprintf(stderr, "write report: %v\n", err)
			return 1
		}
		if flushErr := bw.Flush(); flushErr != nil {
			fmt.Fprintf(stderr, "write stdout: %v\n", flushErr)
			return 1
		}
		printSummary(stderr, stats)

		if hasParseErrors {
			return 1
		}
		if res.HasServerIncident {
			return 3
		}
		if res.HasNewNormalSessions {
			return 4
		}
		return 0
	}

	if flushErr := bw.Flush(); flushErr != nil {
		fmt.Fprintf(stderr, "write stdout: %v\n", flushErr)
		return 1
	}
	printSummary(stderr, stats)
	if hasParseErrors {
		return 1
	}

	return 0
}

func parseArgs(args []string, stdout, stderr io.Writer) (cliConfig, int, bool) {
	fs := flag.NewFlagSet("MyGoTracer", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var cfg cliConfig
	var levelSet, statusSet, pathSet, slowSet, errorsSet bool
	var summarySet, sinceSet, seenFileSet bool

	fs.Func("level", "minimum log level (INFO|WARN|ERROR)", func(s string) error {
		if levelSet {
			return fmt.Errorf("duplicate --level flag")
		}
		levelSet = true
		level, err := parseLevelFlag(s)
		if err != nil {
			return err
		}
		cfg.filter.MinLevel = level
		return nil
	})

	fs.Func("status", "exact HTTP status code (100-599)", func(s string) error {
		if statusSet {
			return fmt.Errorf("duplicate --status flag")
		}
		statusSet = true
		code, err := strconv.Atoi(s)
		if err != nil || code < 100 || code > 599 {
			return fmt.Errorf("invalid status %q: must be 100-599", s)
		}
		cfg.filter.Status = &code
		return nil
	})

	fs.Func("path", "substring to match against decoded HTTP path", func(s string) error {
		if pathSet {
			return fmt.Errorf("duplicate --path flag")
		}
		pathSet = true
		cfg.filter.PathKeyword = &s
		return nil
	})

	fs.Func("slow", "minimum HTTP duration_ms (>= 0)", func(s string) error {
		if slowSet {
			return fmt.Errorf("duplicate --slow flag")
		}
		slowSet = true
		ms, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(ms) || math.IsInf(ms, 0) || ms < 0 {
			return fmt.Errorf("invalid slow threshold %q: must be >= 0", s)
		}
		cfg.filter.SlowMs = &ms
		return nil
	})

	fs.BoolFunc("errors-only", "include only records with an error field", func(s string) error {
		if errorsSet {
			return fmt.Errorf("duplicate --errors-only flag")
		}
		errorsSet = true
		b, err := strconv.ParseBool(s)
		if err != nil {
			return err
		}
		cfg.filter.ErrorsOnly = b
		return nil
	})

	fs.BoolFunc("summary", "print operational observation summary instead of raw log lines", func(s string) error {
		if summarySet {
			return fmt.Errorf("duplicate --summary flag")
		}
		summarySet = true
		b, err := strconv.ParseBool(s)
		if err != nil {
			return err
		}
		cfg.summary = b
		return nil
	})

	fs.Func("since", "include records at or after RFC3339 timestamp", func(s string) error {
		if sinceSet {
			return fmt.Errorf("duplicate --since flag")
		}
		sinceSet = true
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return err
		}
		cfg.filter.Since = &t
		return nil
	})

	fs.Func("seen-file", "path to seen visitor hashes file (requires --summary)", func(s string) error {
		if seenFileSet {
			return fmt.Errorf("duplicate --seen-file flag")
		}
		seenFileSet = true
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			return fmt.Errorf("invalid --seen-file: path must not be empty")
		}
		cfg.seenFile = trimmed
		return nil
	})

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(stdout)
			return cfg, 0, false
		}
		fmt.Fprintf(stderr, "error: %v\n", err)
		printUsage(stderr)
		return cfg, 2, false
	}

	if fs.NArg() != 1 {
		printUsage(stderr)
		return cfg, 2, false
	}

	if !cfg.summary && seenFileSet {
		fmt.Fprintln(stderr, "error: --seen-file requires --summary")
		printUsage(stderr)
		return cfg, 2, false
	}

	cfg.input = fs.Arg(0)
	return cfg, 0, true
}

func parseLevelFlag(s string) (logparse.Level, error) {
	switch strings.ToUpper(s) {
	case "INFO":
		return logparse.Info, nil
	case "WARN":
		return logparse.Warn, nil
	case "ERROR":
		return logparse.Error, nil
	default:
		return logparse.LevelUnknown, fmt.Errorf("unsupported level: %s", s)
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `MyGoTracer

Usage: mygotracer [OPTIONS] <INPUT>

Arguments:
  <INPUT>                 Path to a JSONL log file, or "-" for standard input

Options:
  --level <LEVEL>         Minimum log level to include (INFO, WARN, ERROR)
  --status <CODE>         Exact HTTP status code to include (100-599)
  --path <KEYWORD>        Substring to match against decoded HTTP path and query
  --errors-only           Include only records that contain an error field
  --slow <MS>             Minimum HTTP duration_ms to include (>= 0)
  --summary               Print operational summary report instead of log lines
  --since <RFC3339>       Include records at or after RFC3339 timestamp
  --seen-file <PATH>      Track unique normal sessions in state file (requires --summary)
  -h, --help              Show this help message and exit`)
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}

	return term.IsTerminal(int(f.Fd()))
}

func writeRecord(w io.Writer, rec logparse.LogRecord, useColor bool) error {
	var err error

	switch r := rec.(type) {
	case logparse.SystemEventLog:
		_, err = fmt.Fprintf(w, "%s %s %s",
			formatTime(r.RawTime, useColor),
			formatLevel(r.Level, useColor),
			r.Msg,
		)

	case logparse.HTTPRequestLog:
		_, err = fmt.Fprintf(w, "%s %s %-6s %s %s",
			formatTime(r.RawTime, useColor),
			formatLevel(r.Level, useColor),
			r.Method,
			logparse.DecodePath(r.Path),
			formatStatus(r.Status, useColor),
		)
		if err == nil && r.DurationMs != nil {
			_, err = fmt.Fprintf(w, " (%.2fms)", *r.DurationMs)
		}
		if err == nil && r.Remote != "" {
			remote := r.Remote
			if useColor {
				remote = gray + remote + reset
			}
			_, err = fmt.Fprintf(w, " [%s]", remote)
		}

	default:
		_, err = fmt.Fprintf(w, "%s %s %s",
			formatTime(rec.Time(), useColor),
			formatLevel(rec.RecordLevel(), useColor),
			rec.Message(),
		)
	}
	if err != nil {
		return err
	}

	if err = writeErrorLine(w, rec.RecordError(), useColor); err != nil {
		return err
	}

	_, err = io.WriteString(w, "\n")
	return err
}

func writeErrorLine(w io.Writer, err *string, useColor bool) error {
	if err == nil {
		return nil
	}
	errLabel := fmt.Sprintf("└─Error: %q", *err)
	if useColor {
		errLabel = boldRed + errLabel + reset
	}
	_, writeErr := fmt.Fprintf(w, "\n%s%s", strings.Repeat(" ", 35), errLabel)
	return writeErr
}

func formatTime(t string, useColor bool) string {
	t = fmt.Sprintf("%-33s", t)
	if useColor {
		t = gray + t + reset
	}
	return t
}

func formatLevel(l logparse.Level, useColor bool) string {
	padded := fmt.Sprintf("%-7s", fmt.Sprintf("[%s]", l))
	if !useColor {
		return padded
	}
	switch l {
	case logparse.Info:
		return cyan + padded + reset
	case logparse.Warn:
		return yellow + padded + reset
	case logparse.Error:
		return red + padded + reset
	default:
		return padded
	}
}

func formatStatus(status int, useColor bool) string {
	text := fmt.Sprintf("%d", status)
	if !useColor {
		return text
	}
	switch {
	case status >= 500:
		return red + text + reset
	case status >= 400:
		return yellow + text + reset
	case status >= 200 && status < 300:
		return green + text + reset
	default:
		return text
	}
}

func printSummary(w io.Writer, s logparse.StreamSummary) {
	if s.SyntaxErrors == 0 && s.SchemaErrors == 0 {
		return
	}

	fmt.Fprintf(w, "\n  summary: valid=%d syntax_errors=%d schema_errors=%d\n",
		s.ValidRecords, s.SyntaxErrors, s.SchemaErrors)

	if len(s.SyntaxErrorLines) > 0 {
		printErrorLines(w, "syntax", s.SyntaxErrors, s.SyntaxErrorLines)
	}
	if len(s.SchemaErrorLines) > 0 {
		printErrorLines(w, "schema", s.SchemaErrors, s.SchemaErrorLines)
	}
	fmt.Fprintln(w)
}

func printErrorLines(w io.Writer, kind string, total int, lines []int) {
	if omitted := total - len(lines); omitted > 0 {
		fmt.Fprintf(w, "  - %s error lines: %v (+%d more)\n", kind, lines, omitted)
		return
	}
	fmt.Fprintf(w, "  - %s error lines: %v\n", kind, lines)
}
