package summary

import (
	"fmt"
	"io"
	"time"

	"github.com/kkssss123/mygotracer/internal/logparse"
)

var orderedIncidentKinds = []IncidentKind{
	IncidentPanic,
	IncidentAbnormalRestart,
	IncidentHTTP5xx,
	IncidentStreamInterrupt,
	Incident2xxError,
}

func WriteReport(
	w io.Writer,
	stats logparse.StreamSummary,
	res Result,
	seenEnabled bool,
	now time.Time,
) error {
	if _, err := fmt.Fprintf(w, "MyGoTracer Operational Summary (%s)\n", now.Format(time.RFC3339)); err != nil {
		return err
	}

	// 0. Input Quality
	if _, err := fmt.Fprintf(w, "\n[Input Quality]\n"+
		"- Total lines: %d\n"+
		"- Valid records: %d\n"+
		"- Valid HTTP requests: %d (filtered: %d)\n"+
		"- JSON syntax errors: %d\n"+
		"- Schema errors: %d\n",
		stats.TotalLines,
		stats.ValidRecords,
		stats.HTTPRequests,
		res.FilteredHTTPRequests,
		stats.SyntaxErrors,
		stats.SchemaErrors,
	); err != nil {
		return err
	}

	// 1. Health & Triage
	totalIncidents := 0
	for _, kind := range orderedIncidentKinds {
		totalIncidents += res.IncidentCounts[kind]
	}

	if _, err := fmt.Fprintf(w, "\n[Health & Triage]\n"+
		"- Server status: %s\n"+
		"- Total actionable incidents: %d\n"+
		"- Client-canceled 2xx errors (excluded from exit 3): %d\n",
		res.ServerStatus,
		totalIncidents,
		res.ClientCancels,
	); err != nil {
		return err
	}

	for _, kind := range orderedIncidentKinds {
		if _, err := fmt.Fprintf(w, "  * %s: %d\n", kind, res.IncidentCounts[kind]); err != nil {
			return err
		}
	}

	if len(res.RecentIncidents) > 0 {
		if _, err := fmt.Fprintln(w, "- Recent incidents (newest first, up to 10):"); err != nil {
			return err
		}
		for _, inc := range res.RecentIncidents {
			if err := writeIncidentLine(w, inc); err != nil {
				return err
			}
		}
		if omitted := totalIncidents - len(res.RecentIncidents); omitted > 0 {
			if _, err := fmt.Fprintf(w, "  ... (+%d more)\n", omitted); err != nil {
				return err
			}
		}
	}

	// 2. Demo Funnel
	if _, err := fmt.Fprintf(w, "\n[Demo Funnel]\n"+
		"- Note: Independent unique client key counts (estimated; subject to NAT/IP changes)\n"+
		"- Landing page (GET /): %d\n"+
		"- Login success (POST /api/login 204): %d\n"+
		"- Directory browse (GET /api/entries, empty q): %d\n"+
		"- File search (GET /api/entries, non-empty q): %d\n"+
		"- File/media view (GET /api/files): %d\n"+
		"- Multi-select ZIP download (POST /api/download-zip): %d\n",
		res.LandingSessions,
		res.LoginSessions,
		res.BrowseSessions,
		res.SearchSessions,
		res.FileViewSessions,
		res.ZipSessions,
	); err != nil {
		return err
	}

	if len(res.TopZIPPaths) == 0 {
		if _, err := fmt.Fprintln(w, "- Top observed ZIP paths: none"); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintln(w, "- Top observed ZIP paths (up to 5):"); err != nil {
			return err
		}
		for i, p := range res.TopZIPPaths {
			if _, err := fmt.Fprintf(w, "  %d. %s (%d requests)\n", i+1, p.Path, p.Requests); err != nil {
				return err
			}
		}
	}

	// 3. Noise Separation
	if _, err := fmt.Fprintf(w, "\n[Noise Separation]\n"+
		"- 404 Not Found responses (excluded from exit 3): %d\n"+
		"- Failed login attempts (POST /api/login 401): %d\n"+
		"- TLS handshake errors: %d\n",
		res.NotFoundCount,
		res.FailedLoginCount,
		res.TLSHandshakeErrors,
	); err != nil {
		return err
	}

	// 4. Privacy & Exit Code
	hasParseErrors := stats.SyntaxErrors > 0 || stats.SchemaErrors > 0
	exitSummary := determineExitSummary(hasParseErrors, res)

	seenLine := "disabled (--seen-file not set)"
	if seenEnabled {
		seenLine = fmt.Sprintf("enabled (new normal sessions registered: %d at %s)", res.NewNormalSessions, now.Format(time.RFC3339))
	}

	_, err := fmt.Fprintf(w, "\n[Privacy & Exit Codes]\n"+
		"- Unidentifiable remote addresses excluded: %d\n"+
		"- New normal session detection: %s\n"+
		"- Exit status: %s\n",
		res.UnidentifiableRemote,
		seenLine,
		exitSummary,
	)
	return err
}

func writeIncidentLine(w io.Writer, inc Incident) error {
	t := fmt.Sprintf("%-35s", fmt.Sprintf("[%s]", inc.RawTime))

	if inc.Method != "" || inc.Path != "" || inc.Status != 0 {
		if inc.Status != 0 {
			_, err := fmt.Fprintf(w, "  - %s %s: %s %s (%d) - %s\n",
				t, inc.Kind, inc.Method, inc.Path, inc.Status, inc.Err)
			return err
		}
		_, err := fmt.Fprintf(w, "  - %s %s: %s %s - %s\n",
			t, inc.Kind, inc.Method, inc.Path, inc.Err)
		return err
	}
	_, err := fmt.Fprintf(w, "  - %s %s: %s\n", t, inc.Kind, inc.Msg)
	return err
}

func determineExitSummary(hasParseErrors bool, res Result) string {
	switch {
	case hasParseErrors:
		return "1 (parse/input errors detected)"
	case res.HasServerIncident:
		return "3 (actionable server incident detected)"
	case res.HasNewNormalSessions:
		return "4 (new normal session registered)"
	default:
		return "0"
	}
}
