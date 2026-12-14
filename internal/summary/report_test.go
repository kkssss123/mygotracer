package summary

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kkssss123/mygotracer/internal/logparse"
)

func TestWriteReport_SectionsAndPrivacyRedaction(t *testing.T) {
	const (
		testSalt     = "test-salt"
		visitorIP    = "203.0.113.77"
		operatorIP   = "198.51.100.10"
		tlsRawRemote = "192.0.2.99:48123"
	)

	hasher := NewClientHasher(testSalt)
	visitorHash := hasher.Hash(visitorIP)
	operatorHash := hasher.Hash(operatorIP)

	operatorIPs := map[string]struct{}{operatorHash: {}}
	seen := make(map[string]struct{})
	c := NewCollector(hasher, operatorIPs, seen)

	t0 := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)

	records := []logparse.LogRecord{
		logparse.SystemEventLog{
			RawTime:   "2026-12-14T15:00:00Z",
			Timestamp: t0,
			Level:     logparse.Info,
			Msg:       "Server started",
		},
		logparse.SystemEventLog{
			RawTime:   "2026-12-14T15:00:01Z",
			Timestamp: t0.Add(time.Second),
			Level:     logparse.Warn,
			Msg:       "http: TLS handshake error from " + tlsRawRemote + ": EOF",
		},
		logparse.HTTPRequestLog{
			RawTime:   "2026-12-14T15:00:02Z",
			Timestamp: t0.Add(2 * time.Second),
			Level:     logparse.Info,
			Method:    "POST",
			Path:      "/api/login",
			Status:    204,
			Remote:    visitorIP + ":51000",
		},
		logparse.HTTPRequestLog{
			RawTime:   "2026-12-14T15:00:03Z",
			Timestamp: t0.Add(3 * time.Second),
			Level:     logparse.Info,
			Method:    "POST",
			Path:      "/api/download-zip",
			Status:    200,
			Remote:    visitorIP + ":51001",
			Paths:     []string{"/images/something.zip", "/docs/nothing.pdf", "...(+2 more)"},
		},
		logparse.HTTPRequestLog{
			RawTime:   "2026-12-14T15:00:04Z",
			Timestamp: t0.Add(4 * time.Second),
			Level:     logparse.Info,
			Method:    "GET",
			Path:      "/api/files?path=/.secret&token=abc",
			Status:    200,
			Remote:    operatorIP + ":60000",
			Err:       new("context canceled"),
		},
		logparse.HTTPRequestLog{
			RawTime:   "2026-12-14T15:00:05Z",
			Timestamp: t0.Add(5 * time.Second),
			Level:     logparse.Error,
			Method:    "GET",
			Path:      "/api/files?path=/broken",
			Status:    500,
			Remote:    visitorIP + ":51002",
			Err:       new("read disk failed"),
		},
	}

	for _, rec := range records {
		c.Observe(rec, true)
	}

	stats := logparse.StreamSummary{
		ValidRecords: len(records),
	}
	now := time.Date(2026, 12, 14, 16, 0, 0, 0, time.UTC)

	var buf bytes.Buffer
	if err := WriteReport(&buf, stats, c.Result(), true, now); err != nil {
		t.Fatalf("WriteReport failed: %v", err)
	}

	out := buf.String()

	for _, section := range []string{
		"[Input Quality]",
		"[Health & Triage]",
		"[Demo Funnel]",
		"[Noise Separation]",
		"[Privacy & Exit Codes]",
	} {
		if !strings.Contains(out, section) {
			t.Errorf("missing section %q in report:\n%s", section, out)
		}
	}

	for _, forbidden := range []string{
		testSalt,
		visitorIP,
		operatorIP,
		visitorHash,
		operatorHash,
		tlsRawRemote,
		"token=abc",
		"/broken",
	} {
		if strings.Contains(out, forbidden) {
			t.Errorf("report leaked sensitive string %q:\n%s", forbidden, out)
		}
	}

	for _, want := range []string{
		"Server status: running (liveness not guaranteed)",
		"Client-canceled 2xx errors (excluded from exit 3): 1",
		"5xx response: 1",
		"Login success (POST /api/login 204): 1",
		"1. /docs/nothing.pdf (1 requests)",
		"TLS handshake errors: 1",
		"New normal session detection: enabled (new normal sessions registered: 1 at 2026-12-14T16:00:00Z)",
		"Exit status: 3 (actionable server incident detected)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in report:\n%s", want, out)
		}
	}
}

func TestWriteReport_IncidentOverflowAndDisabledSeen(t *testing.T) {
	hasher := NewClientHasher("salt")
	c := NewCollector(hasher, nil, nil)

	t0 := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	for i := range 12 {
		c.Observe(logparse.HTTPRequestLog{
			RawTime:   fmt.Sprintf("2026-12-14T15:00:%02dZ", i),
			Timestamp: t0.Add(time.Duration(i) * time.Second),
			Level:     logparse.Error,
			Method:    "GET",
			Path:      "/api/files",
			Status:    502,
			Err:       new("bad gateway"),
		}, true)
	}

	var buf bytes.Buffer
	err := WriteReport(&buf, logparse.StreamSummary{ValidRecords: 12}, c.Result(), false, t0)
	if err != nil {
		t.Fatalf("WriteReport failed: %v", err)
	}

	out := buf.String()
	if !strings.Contains(out, "... (+2 more)") {
		t.Errorf("expected overflow indicator (+2 more), got:\n%s", out)
	}
	if !strings.Contains(out, "disabled (--seen-file not set)") {
		t.Errorf("expected disabled seen-file notice, got:\n%s", out)
	}
}

func TestWriteReport_InputQualityCountsUnfilteredHTTPRequests(t *testing.T) {
	hasher := NewClientHasher("salt")
	c := NewCollector(hasher, nil, nil)

	t0 := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)

	c.Observe(logparse.HTTPRequestLog{
		RawTime:   "2026-12-14T15:00:01Z",
		Timestamp: t0,
		Level:     logparse.Info,
		Method:    "GET",
		Path:      "/",
		Status:    200,
	}, false)

	c.Observe(logparse.HTTPRequestLog{
		RawTime:   "2026-12-14T15:00:02Z",
		Timestamp: t0.Add(time.Second),
		Level:     logparse.Info,
		Method:    "GET",
		Path:      "/api/files",
		Status:    200,
	}, true)

	stats := logparse.StreamSummary{
		ValidRecords: 2,
		HTTPRequests: 2,
	}

	var buf bytes.Buffer
	if err := WriteReport(&buf, stats, c.Result(), false, t0); err != nil {
		t.Fatalf("WriteReport failed: %v", err)
	}

	out := buf.String()
	want := "- Valid HTTP requests: 2 (filtered: 1)"
	if !strings.Contains(out, want) {
		t.Errorf("expected %q in report:\n%s", want, out)
	}
}
