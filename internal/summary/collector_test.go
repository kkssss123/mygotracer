package summary

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kkssss123/mygotracer/internal/logparse"
)

func collectorTestTime(minute int) time.Time {
	return time.Date(2026, 12, 14, 12, minute, 0, 0, time.UTC)
}

func collectorTestHTTPRequest(at time.Time, method, path string, status int, remote string, err *string, paths ...string) logparse.HTTPRequestLog {
	return logparse.HTTPRequestLog{
		RawTime:   at.Format(time.RFC3339),
		Timestamp: at,
		Level:     logparse.Info,
		Msg:       "http request",
		Method:    method,
		Path:      path,
		Status:    status,
		Remote:    remote,
		Err:       err,
		Paths:     paths,
	}
}

func collectorTestSystemEvent(at time.Time, msg string, err *string) logparse.SystemEventLog {
	return logparse.SystemEventLog{
		RawTime:   at.Format(time.RFC3339),
		Timestamp: at,
		Level:     logparse.Error,
		Msg:       msg,
		Err:       err,
	}
}

func TestCollector_TracksServerStateOutsideFilter(t *testing.T) {
	tests := []struct {
		name                string
		includeRestart      bool
		wantRestartIncident int
		wantRecentIncidents int
	}{
		{
			name:                "filtered restart updates state but is not an incident",
			includeRestart:      false,
			wantRestartIncident: 0,
			wantRecentIncidents: 0,
		},
		{
			name:                "matching restart updates state and records incident",
			includeRestart:      true,
			wantRestartIncident: 1,
			wantRecentIncidents: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			collector := NewCollector(NewClientHasher("salt"), nil, nil)
			start := collectorTestSystemEvent(collectorTestTime(0), "Server started", nil)
			restart := collectorTestSystemEvent(collectorTestTime(1), "Server started", nil)
			stop := collectorTestSystemEvent(collectorTestTime(2), "Server stopped successfully", nil)

			collector.Observe(start, false)
			if got := collector.Result().ServerStatus; got != StatusRunning {
				t.Fatalf("status after filtered start = %v, want %v", got, StatusRunning)
			}

			collector.Observe(restart, tt.includeRestart)
			result := collector.Result()
			if result.ServerStatus != StatusRunning {
				t.Errorf("status after restart = %v, want %v", result.ServerStatus, StatusRunning)
			}
			if got := result.IncidentCounts[IncidentAbnormalRestart]; got != tt.wantRestartIncident {
				t.Errorf("restart incident count = %d, want %d", got, tt.wantRestartIncident)
			}
			if got := len(result.RecentIncidents); got != tt.wantRecentIncidents {
				t.Errorf("recent incident count = %d, want %d", got, tt.wantRecentIncidents)
			}

			collector.Observe(stop, true)
			if got := collector.Result().ServerStatus; got != StatusStopped {
				t.Errorf("status after normal stop = %v, want %v", got, StatusStopped)
			}
		})
	}
}

func TestCollector_CollectsStreamInOnePass(t *testing.T) {
	input := "" +
		`{"time":"2026-12-14T12:00:00Z","level":"INFO","msg":"Server started"}` + "\n" +
		`{"time":"2026-12-14T12:01:00Z","level":"INFO","msg":"Server started"}` + "\n" +
		`{"time":"2026-12-14T12:02:00Z","level":"ERROR","msg":"http request","method":"GET","path":"/api/files?q=private","status":500,"remote":"203.0.113.1:5000","error":"read failed"}` + "\n"
	since := collectorTestTime(1)
	filter := logparse.Filter{Since: &since}
	collector := NewCollector(NewClientHasher("salt"), nil, nil)

	streamSummary, err := logparse.ReadStream(strings.NewReader(input), func(rec logparse.LogRecord) error {
		collector.Observe(rec, filter.Matches(rec))
		return nil
	})
	if err != nil {
		t.Fatalf("ReadStream() error = %v", err)
	}
	if streamSummary.ValidRecords != 3 || streamSummary.HTTPRequests != 1 {
		t.Errorf("stream counts = %+v, want 3 valid records and 1 HTTP request", streamSummary)
	}

	result := collector.Result()
	if result.ServerStatus != StatusRunning {
		t.Errorf("server status = %v, want %v", result.ServerStatus, StatusRunning)
	}
	if result.IncidentCounts[IncidentAbnormalRestart] != 1 || result.IncidentCounts[IncidentHTTP5xx] != 1 {
		t.Errorf("incident counts = %v, want one restart and one 5xx", result.IncidentCounts)
	}
	if result.FilteredHTTPRequests != 1 {
		t.Errorf("filtered HTTP requests = %d, want 1", result.FilteredHTTPRequests)
	}
	if len(result.RecentIncidents) != 2 || result.RecentIncidents[0].Path != "/api/files" {
		t.Errorf("recent incidents = %+v, want two incidents with query-free path", result.RecentIncidents)
	}
}

func TestCollector_HealthTriageAndBoundedRecentIncidents(t *testing.T) {
	collector := NewCollector(NewClientHasher("salt"), nil, nil)
	panicEvent := collectorTestSystemEvent(collectorTestTime(0), "panic recovered", new("panic\n details"))
	panicEvent.Method = "GET"
	panicEvent.Path = "/api/files?path=private"
	collector.Observe(panicEvent, true)

	cancel := "request context CANCELED by client"
	collector.Observe(collectorTestHTTPRequest(collectorTestTime(1), "GET", "/api/files?path=x", 200, "203.0.113.1", &cancel), true)
	timeout := "i/o timeout"
	collector.Observe(collectorTestHTTPRequest(collectorTestTime(2), "GET", "/api/files?path=x", 200, "203.0.113.1", &timeout), true)
	serverErr := "context canceled, but this is a 500"
	collector.Observe(collectorTestHTTPRequest(collectorTestTime(3), "GET", "/api/files?path=x", 500, "203.0.113.1", &serverErr), true)

	result := collector.Result()
	if result.ClientCancels != 1 {
		t.Errorf("client cancels = %d, want 1", result.ClientCancels)
	}
	if result.IncidentCounts[IncidentStreamInterrupt] != 1 {
		t.Errorf("stream interruptions = %d, want 1", result.IncidentCounts[IncidentStreamInterrupt])
	}
	if result.IncidentCounts[IncidentHTTP5xx] != 1 {
		t.Errorf("5xx incidents = %d, want 1", result.IncidentCounts[IncidentHTTP5xx])
	}
	if got := result.RecentIncidents[0].Path; got != "/api/files" {
		t.Errorf("incident path = %q, want query-free path", got)
	}
	panicIncident := result.RecentIncidents[len(result.RecentIncidents)-1]
	if panicIncident.Err != "panic details" || panicIncident.Method != "GET" || panicIncident.Path != "/api/files" {
		t.Errorf("panic incident = %+v, want normalized error and request context", panicIncident)
	}

	longError := strings.Repeat("에", 121)
	for i := range 12 {
		err := fmt.Sprintf("failure %d", i)
		if i == 11 {
			err = longError
		}
		collector.Observe(collectorTestHTTPRequest(collectorTestTime(10+i), "GET", "/broken?q=secret", 500, "203.0.113.2", &err), true)
	}

	result = collector.Result()
	if result.IncidentCounts[IncidentHTTP5xx] != 13 {
		t.Errorf("5xx incidents = %d, want 13", result.IncidentCounts[IncidentHTTP5xx])
	}
	if len(result.RecentIncidents) != MaxIncidentRecord {
		t.Fatalf("recent incident count = %d, want %d", len(result.RecentIncidents), MaxIncidentRecord)
	}
	if !result.RecentIncidents[0].Timestamp.After(result.RecentIncidents[len(result.RecentIncidents)-1].Timestamp) {
		t.Errorf("recent incidents are not newest first: %+v", result.RecentIncidents)
	}
	if got := len([]rune(result.RecentIncidents[0].Err)); got != 123 {
		t.Errorf("truncated error length = %d runes, want 123", got)
	}
	if strings.Contains(result.RecentIncidents[0].Path, "?") {
		t.Errorf("incident path contains query: %q", result.RecentIncidents[0].Path)
	}

	emptyError := ""
	collector.Observe(collectorTestHTTPRequest(collectorTestTime(30), "GET", "/empty", 200, "203.0.113.3", &emptyError), true)
	if got := collector.Result().RecentIncidents[0].Err; got != "(empty error)" {
		t.Errorf("empty error display = %q, want %q", got, "(empty error)")
	}
}

func TestCollector_FunnelNoiseAndNewSessions(t *testing.T) {
	hasher := NewClientHasher("salt")
	operatorID := hasher.Hash(NormalizeIP("203.0.113.9"))
	seen := map[string]struct{}{}
	collector := NewCollector(hasher, map[string]struct{}{operatorID: {}}, seen)
	remote := "203.0.113.1:5000"
	at := collectorTestTime(0)

	records := []logparse.HTTPRequestLog{
		collectorTestHTTPRequest(at, "GET", "/", 304, remote, nil),
		collectorTestHTTPRequest(at, "POST", "/api/login", 204, remote, nil),
		collectorTestHTTPRequest(at, "GET", "/api/entries", 200, remote, nil),
		collectorTestHTTPRequest(at, "GET", "/api/entries?q=hello+world", 200, remote, nil),
		collectorTestHTTPRequest(at, "GET", "/api/files?path=a", 206, remote, nil),
		collectorTestHTTPRequest(at, "POST", "/api/download-zip", 200, remote, nil,
			"/a.txt", "/a.txt", "...(+3 more)", ""),
		collectorTestHTTPRequest(at, "POST", "/api/download-zip", 200, remote, nil, "/a.txt", "/b.txt"),
		collectorTestHTTPRequest(at, "GET", "/api/entries?q=%ZZ", 200, remote, nil),
		collectorTestHTTPRequest(at, "GET", "/", 200, "203.0.113.9", nil),
		collectorTestHTTPRequest(at, "GET", "/api/entries", 200, "203.0.113.2, 10.0.0.2", nil),
		collectorTestHTTPRequest(at, "GET", "/api/files", 200, "", nil),
	}
	for _, record := range records {
		collector.Observe(record, true)
	}

	errMsg := "should not enter funnel"
	collector.Observe(collectorTestHTTPRequest(at, "GET", "/", 200, remote, &errMsg), true)
	collector.Observe(collectorTestHTTPRequest(at, "GET", "/api/files", 500, remote, nil), true)
	collector.Observe(collectorTestHTTPRequest(at, "GET", "/missing", 404, remote, nil), true)
	collector.Observe(collectorTestHTTPRequest(at, "POST", "/api/login", 401, remote, nil), true)
	collector.Observe(collectorTestSystemEvent(at, "http: TLS handshake error from [private-address]", nil), true)
	collector.Observe(collectorTestHTTPRequest(at, "GET", "/ignored", 404, remote, nil), false)

	result := collector.Result()
	if result.LandingSessions != 1 || result.LoginSessions != 1 ||
		result.BrowseSessions != 1 || result.SearchSessions != 1 ||
		result.FileViewSessions != 1 || result.ZipSessions != 1 {
		t.Errorf("funnel counts = %+v, want one client at each stage", result)
	}
	if result.NewNormalSessions != 1 || !result.HasNewNormalSessions || len(seen) != 1 {
		t.Errorf("new session count = %d, active = %v, seen size = %d; want 1, true, 1",
			result.NewNormalSessions, result.HasNewNormalSessions, len(seen))
	}
	wantPaths := []PathCount{
		{Path: "/a.txt", Requests: 2},
		{Path: "/b.txt", Requests: 1},
	}
	if !slices.Equal(result.TopZIPPaths, wantPaths) {
		t.Errorf("ZIP path ranking = %+v, want %+v", result.TopZIPPaths, wantPaths)
	}
	if result.UnidentifiableRemote != 2 {
		t.Errorf("unidentifiable remote count = %d, want 2", result.UnidentifiableRemote)
	}
	if result.NotFoundCount != 1 {
		t.Errorf("404 count = %d, want 1", result.NotFoundCount)
	}
	if result.FailedLoginCount != 1 || result.TLSHandshakeErrors != 1 {
		t.Errorf("noise counts = login %d, TLS %d; want 1 each",
			result.FailedLoginCount, result.TLSHandshakeErrors)
	}
}

func TestCollector_SeenFileRules(t *testing.T) {
	hasher := NewClientHasher("salt")
	at := collectorTestTime(0)

	t.Run("previously seen client is not registered again", func(t *testing.T) {
		clientID := hasher.Hash(NormalizeIP("203.0.113.10"))
		seen := map[string]struct{}{clientID: {}}
		collector := NewCollector(hasher, nil, seen)

		collector.Observe(collectorTestHTTPRequest(at, "GET", "/", 200, "203.0.113.10", nil), true)
		collector.Observe(collectorTestHTTPRequest(at, "POST", "/api/login", 204, "203.0.113.10", nil), true)
		collector.Observe(collectorTestHTTPRequest(at, "GET", "/api/entries", 200, "203.0.113.10", nil), true)

		if got := collector.Result().NewNormalSessions; got != 0 {
			t.Errorf("new sessions = %d, want 0", got)
		}
	})

	t.Run("funnel is counted when new-session detection is disabled", func(t *testing.T) {
		collector := NewCollector(hasher, nil, nil)
		collector.Observe(collectorTestHTTPRequest(at, "GET", "/", 200, "203.0.113.11", nil), true)
		collector.Observe(collectorTestHTTPRequest(at, "POST", "/api/login", 204, "203.0.113.11", nil), true)

		result := collector.Result()
		if result.HasNewNormalSessions {
			t.Error("new-session detection should be disabled without seen-file state")
		}
		if result.LandingSessions != 1 || result.LoginSessions != 1 {
			t.Errorf("funnel counts = landing %d, login %d; want 1 each",
				result.LandingSessions, result.LoginSessions)
		}
	})
}

func TestCollector_TopZIPPaths(t *testing.T) {
	collector := NewCollector(NewClientHasher("salt"), nil, nil)
	at := collectorTestTime(0)

	for i, path := range []string{"/a", "/b", "/c", "/d", "/e", "/f"} {
		for n := 0; n < 6-i; n++ {
			collector.Observe(collectorTestHTTPRequest(at, "POST", "/api/download-zip", 200, "203.0.113.1", nil, path), true)
		}
	}

	want := []PathCount{
		{Path: "/a", Requests: 6},
		{Path: "/b", Requests: 5},
		{Path: "/c", Requests: 4},
		{Path: "/d", Requests: 3},
		{Path: "/e", Requests: 2},
	}
	if got := collector.Result().TopZIPPaths; !slices.Equal(got, want) {
		t.Errorf("TopZIPPaths = %+v, want %+v", got, want)
	}
}

func TestCollector_UnknownWithoutServerMarkers(t *testing.T) {
	result := NewCollector(NewClientHasher("salt"), nil, nil).Result()
	if result.ServerStatus != StatusUnknown {
		t.Errorf("server status = %v, want %v", result.ServerStatus, StatusUnknown)
	}
	if result.HasServerIncident {
		t.Error("unknown server status alone must not trigger an incident")
	}
}
