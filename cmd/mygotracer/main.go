package main

import (
	"bufio"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/kkssss123/mygotracer/internal/logparse"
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

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout io.Writer, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: mygotracer <file | ->")
		return 2
	}

	r := stdin
	if args[0] != "-" {
		f, err := os.Open(args[0])
		if err != nil {
			fmt.Fprintf(stderr, "open file: %v\n", err)
			return 1
		}
		defer f.Close()
		r = f
	}

	useColor := isTerminal(stdout)
	bw := bufio.NewWriter(stdout)
	summary, err := logparse.ReadStream(r, func(rec logparse.LogRecord) error {
		_, writeErr := fmt.Fprintln(bw, formatRecord(rec, useColor))
		return writeErr
	})

	flushErr := bw.Flush()
	printSummary(stderr, summary)

	if err != nil {
		fmt.Fprintf(stderr, "stream error: %v\n", err)
		return 1
	}
	if flushErr != nil {
		fmt.Fprintf(stderr, "write stdout: %v\n", flushErr)
		return 1
	}
	if summary.SyntaxErrors > 0 || summary.SchemaErrors > 0 {
		return 1
	}

	return 0
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}

	return term.IsTerminal(int(f.Fd()))
}

func formatRecord(rec logparse.LogRecord, useColor bool) string {
	var b strings.Builder
	
	switch r := rec.(type) {
	case logparse.SystemEventLog:
		fmt.Fprintf(&b, "%s %s %s",
			formatTime(r.RawTime, useColor),
			formatLevel(r.Level, useColor),
			r.Msg,
		)

	case logparse.HttpRequestLog:
		fmt.Fprintf(&b, "%s %s %-6s %s %s",
			formatTime(r.RawTime, useColor),
			formatLevel(r.Level, useColor),
			r.Method,
			decodePath(r.Path),
			formatStatus(r.Status, useColor),
		)

		if r.DurationMs != nil {
			fmt.Fprintf(&b, " (%.2fms)", *r.DurationMs)
		}
		if r.Remote != "" {
			if useColor {
				r.Remote = gray + r.Remote + reset
			}
			fmt.Fprintf(&b, " [%s]", r.Remote)
		}

	default:
		fmt.Fprintf(&b, "%s %s %s",
			formatTime(rec.Time(), useColor),
			formatLevel(rec.RecordLevel(), useColor),
			rec.Message(),
		)
	}

	appendErrorLine(&b, rec.RecordError(), useColor)
	return b.String()
}

func appendErrorLine(b *strings.Builder, err *string, useColor bool) {
	if err != nil {
		errLabel := fmt.Sprintf("└─Error: %q", *err)
		if useColor {
			errLabel = boldRed + errLabel + reset
		}
		fmt.Fprintf(b, "\n%s%s", strings.Repeat(" ", 35), errLabel)
	}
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

func decodePath(p string) string {
	u, err := url.ParseRequestURI(p)
	if err != nil {
		if unescaped, uErr := url.PathUnescape(p); uErr == nil {
			return unescaped
		}
		return p
	}

	if u.RawQuery == "" {
		return u.Path
	}

	decodedQuery, err := url.QueryUnescape(u.RawQuery)
	if err != nil {
		return u.Path + "?" + u.RawQuery
	}
	return u.Path + "?" + decodedQuery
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
