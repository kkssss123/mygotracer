package summary

import (
	"cmp"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/kkssss123/mygotracer/internal/logparse"
)

type ServerStatus int

const (
	StatusUnknown ServerStatus = iota
	StatusRunning
	StatusStopped
)

func (s ServerStatus) String() string {
	switch s {
	case StatusRunning:
		return "running (liveness not guaranteed)"
	case StatusStopped:
		return "stopped"
	default:
		return "unknown"
	}
}

type IncidentKind string

const (
	IncidentPanic           IncidentKind = "panic recovered"
	IncidentHTTP5xx         IncidentKind = "5xx response"
	IncidentStreamInterrupt IncidentKind = "streaming interruption"
	Incident2xxError        IncidentKind = "2xx error"
	IncidentAbnormalRestart IncidentKind = "abnormal restart"
)

type Incident struct {
	Kind      IncidentKind
	RawTime   string
	Timestamp time.Time
	Msg       string
	Method    string
	Path      string
	Status    int
	Err       string
}

const MaxIncidentRecord = 10
const TopZIPPathCount = 5

type PathCount struct {
	Path     string
	Requests int
}

type Result struct {
	ServerStatus         ServerStatus
	FilteredHTTPRequests int
	IncidentCounts       map[IncidentKind]int
	RecentIncidents      []Incident
	ClientCancels        int
	LandingSessions      int
	LoginSessions        int
	BrowseSessions       int
	SearchSessions       int
	FileViewSessions     int
	ZipSessions          int
	TopZIPPaths          []PathCount
	NotFoundCount        int
	FailedLoginCount     int
	TLSHandshakeErrors   int
	UnidentifiableRemote int
	NewNormalSessions    int
	HasServerIncident    bool
	HasNewNormalSessions bool
}

type Collector struct {
	hasher      *ClientHasher
	operatorIPs map[string]struct{}
	seen        map[string]struct{} // --seen-file 로드 맵 (nil이면 신규 감지 비활성화)

	serverStatus         ServerStatus
	filteredHTTPRequests int
	incidentCounts       map[IncidentKind]int
	recentIncidents      []Incident
	clientCancels        int

	funnelLanding  map[string]struct{} // GET / (2xx, 304, no error)
	funnelLogin    map[string]struct{} // POST /api/login (204, no error)
	funnelBrowse   map[string]struct{} // GET /api/entries, decoded q=="" (2xx, no error)
	funnelSearch   map[string]struct{} // GET /api/entries, decoded q!="" (2xx, no error)
	funnelViewFile map[string]struct{} // GET /api/files (2xx/206/304, no error)
	funnelZip      map[string]struct{} // POST /api/download-zip (2xx, no error)
	zipPathCounts  map[string]int      // 성공 ZIP 요청 내 고유 경로별 요청 등장 횟수

	notFoundCount    int
	failedLoginCount int
	tlsHandshakeErrs int

	unidentifiableRemote int
	newNormalSessions    int
}

func NewCollector(hasher *ClientHasher, operatorIPs map[string]struct{}, seen map[string]struct{}) *Collector {
	return &Collector{
		hasher:         hasher,
		operatorIPs:    operatorIPs,
		seen:           seen,
		serverStatus:   StatusUnknown,
		incidentCounts: make(map[IncidentKind]int),
		funnelLanding:  make(map[string]struct{}),
		funnelLogin:    make(map[string]struct{}),
		funnelBrowse:   make(map[string]struct{}),
		funnelSearch:   make(map[string]struct{}),
		funnelViewFile: make(map[string]struct{}),
		funnelZip:      make(map[string]struct{}),
		zipPathCounts:  make(map[string]int),
	}
}

func (c *Collector) addIncident(inc Incident) {
	c.incidentCounts[inc.Kind]++
	c.recentIncidents = append(c.recentIncidents, inc)
	slices.SortStableFunc(c.recentIncidents, func(a, b Incident) int {
		return b.Timestamp.Compare(a.Timestamp)
	})
	if len(c.recentIncidents) > MaxIncidentRecord {
		c.recentIncidents = c.recentIncidents[:MaxIncidentRecord]
	}
}

var ipAddrPattern = regexp.MustCompile(`(?:\[[0-9a-fA-F:]+\]|[0-9]{1,3}(?:\.[0-9]{1,3}){3})(?::[0-9]{1,5})?`)

func sanitizeError(errPtr *string) string {
	if errPtr == nil {
		return "(empty error)"
	}
	singleLine := strings.Join(strings.Fields(*errPtr), " ")
	if singleLine == "" {
		return "(empty error)"
	}
	redacted := ipAddrPattern.ReplaceAllString(singleLine, "[REDACTED_IP]")
	runes := []rune(redacted)
	if len(runes) > 120 {
		return string(runes[:120]) + "..."
	}
	return redacted
}

func (c *Collector) Observe(rec logparse.LogRecord, matchesFilter bool) {
	abnormalStart := c.CheckServerStatus(rec)
	if !matchesFilter {
		return
	}
	if abnormalStart {
		c.RecordAbnormalStart(rec)
	}
	c.ObserveFiltered(rec)
}

func (c *Collector) CheckServerStatus(rec logparse.LogRecord) bool {
	sys, ok := rec.(logparse.SystemEventLog)
	if !ok {
		return false
	}

	switch sys.Msg {
	case "Server started":
		abnormal := c.serverStatus == StatusRunning
		c.serverStatus = StatusRunning
		return abnormal
	case "Server stopped successfully":
		if c.serverStatus == StatusRunning {
			c.serverStatus = StatusStopped
		}
	}
	return false
}

func (c *Collector) RecordAbnormalStart(rec logparse.LogRecord) {
	c.addIncident(Incident{
		Kind:      IncidentAbnormalRestart,
		RawTime:   rec.Time(),
		Timestamp: rec.ParsedTime(),
		Msg:       rec.Message(),
	})
}

func (c *Collector) ObserveFiltered(rec logparse.LogRecord) {
	switch r := rec.(type) {
	case logparse.SystemEventLog:
		c.observeSystemEvent(r)
	case logparse.HTTPRequestLog:
		c.observeHTTPRequest(r)
	}
}

func extractPathname(rawPath string) string {
	u, err := url.ParseRequestURI(rawPath)
	if err == nil {
		return u.Path
	}
	if idx := strings.IndexByte(rawPath, '?'); idx >= 0 {
		rawPath = rawPath[:idx]
	}
	if decoded, err := url.PathUnescape(rawPath); err == nil {
		return decoded
	}
	return rawPath
}

func (c *Collector) observeSystemEvent(sys logparse.SystemEventLog) {
	if sys.Msg == "panic recovered" {
		c.addIncident(Incident{
			Kind:      IncidentPanic,
			RawTime:   sys.RawTime,
			Timestamp: sys.Timestamp,
			Msg:       sys.Msg,
			Method:    sys.Method,
			Path:      extractPathname(sys.Path),
			Err:       sanitizeError(sys.Err),
		})
	} else if strings.HasPrefix(sys.Msg, "http: TLS handshake error") {
		c.tlsHandshakeErrs++
	}
}

func (c *Collector) observeHTTPRequest(req logparse.HTTPRequestLog) {
	c.filteredHTTPRequests++

	var clientID string
	if normIP := NormalizeIP(req.Remote); normIP == "" {
		c.unidentifiableRemote++
	} else {
		clientID = c.hasher.Hash(normIP)
	}

	pathname := extractPathname(req.Path)

	switch {
	case req.Status >= 500 && req.Status <= 599:
		c.addIncident(Incident{
			Kind:      IncidentHTTP5xx,
			RawTime:   req.RawTime,
			Timestamp: req.Timestamp,
			Method:    req.Method,
			Path:      pathname,
			Status:    req.Status,
			Err:       sanitizeError(req.Err),
		})

	case req.Status >= 200 && req.Status <= 299 && req.Err != nil:
		if isClientCancel(*req.Err) {
			c.clientCancels++
		} else {
			kind := Incident2xxError
			if (req.Method == "GET" && pathname == "/api/files") ||
				(req.Method == "POST" && pathname == "/api/download-zip") {
				kind = IncidentStreamInterrupt
			}
			c.addIncident(Incident{
				Kind:      kind,
				RawTime:   req.RawTime,
				Timestamp: req.Timestamp,
				Method:    req.Method,
				Path:      pathname,
				Status:    req.Status,
				Err:       sanitizeError(req.Err),
			})
		}

	case req.Status == 404:
		c.notFoundCount++

	case req.Method == "POST" && pathname == "/api/login" && req.Status == 401:
		c.failedLoginCount++
	}

	if clientID == "" {
		return
	}
	if _, isOperator := c.operatorIPs[clientID]; isOperator {
		return
	}

	c.recordFunnelAndSession(clientID, pathname, req)
}

func isClientCancel(err string) bool {
	err = strings.ToLower(err)
	for _, marker := range []string{
		"context canceled",
		"broken pipe",
		"connection reset by peer",
		"connection was aborted",
		"forcibly closed by the remote host",
	} {
		if strings.Contains(err, marker) {
			return true
		}
	}
	return false
}

func (c *Collector) recordFunnelAndSession(clientID, pathname string, req logparse.HTTPRequestLog) {
	if req.Err != nil {
		return
	}

	isTwoXX := req.Status >= 200 && req.Status <= 299
	successful := false
	switch {
	case req.Method == "GET" && pathname == "/" && (isTwoXX || req.Status == 304):
		c.funnelLanding[clientID] = struct{}{}

	case req.Method == "POST" && pathname == "/api/login" && req.Status == 204:
		c.funnelLogin[clientID] = struct{}{}
		successful = true

	case req.Method == "GET" && pathname == "/api/entries" && isTwoXX:
		q, hasQ, validQuery := queryParam(req.Path, "q")
		if !validQuery {
			break
		}
		if !hasQ || q == "" {
			c.funnelBrowse[clientID] = struct{}{}
		} else {
			c.funnelSearch[clientID] = struct{}{}
		}
		successful = true

	case req.Method == "GET" && pathname == "/api/files" && (isTwoXX || req.Status == 304):
		c.funnelViewFile[clientID] = struct{}{}
		successful = true

	case req.Method == "POST" && pathname == "/api/download-zip" && isTwoXX:
		c.funnelZip[clientID] = struct{}{}
		c.countZIPPaths(req.Paths)
		successful = true
	}

	if successful && c.seen != nil {
		if _, exists := c.seen[clientID]; !exists {
			c.seen[clientID] = struct{}{}
			c.newNormalSessions++
		}
	}
}

func queryParam(rawPath, key string) (string, bool, bool) {
	u, err := url.ParseRequestURI(rawPath)
	if err != nil {
		return "", false, false
	}
	values, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", false, false
	}
	value, ok := values[key]
	if !ok || len(value) == 0 {
		return "", false, true
	}
	return value[0], true, true
}

func (c *Collector) countZIPPaths(paths []string) {
	seenInRequest := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		if path == "" || isZIPPathsSentinel(path) {
			continue
		}
		if _, exists := seenInRequest[path]; exists {
			continue
		}
		seenInRequest[path] = struct{}{}
		c.zipPathCounts[path]++
	}
}

func isZIPPathsSentinel(path string) bool {
	const prefix = "...(+"
	const suffix = " more)"
	if !strings.HasPrefix(path, prefix) || !strings.HasSuffix(path, suffix) {
		return false
	}
	n := strings.TrimSuffix(strings.TrimPrefix(path, prefix), suffix)
	if n == "" {
		return false
	}
	for _, r := range n {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (c *Collector) Result() Result {
	counts := maps.Clone(c.incidentCounts)

	paths := make([]PathCount, 0, len(c.zipPathCounts))
	for path, count := range c.zipPathCounts {
		paths = append(paths, PathCount{Path: path, Requests: count})
	}
	slices.SortFunc(paths, func(a, b PathCount) int {
		return cmp.Or(
			cmp.Compare(b.Requests, a.Requests),
			cmp.Compare(a.Path, b.Path),
		)
	})
	if len(paths) > TopZIPPathCount {
		paths = paths[:TopZIPPathCount]
	}

	recent := slices.Clone(c.recentIncidents)
	return Result{
		ServerStatus:         c.serverStatus,
		FilteredHTTPRequests: c.filteredHTTPRequests,
		IncidentCounts:       counts,
		RecentIncidents:      recent,
		ClientCancels:        c.clientCancels,
		LandingSessions:      len(c.funnelLanding),
		LoginSessions:        len(c.funnelLogin),
		BrowseSessions:       len(c.funnelBrowse),
		SearchSessions:       len(c.funnelSearch),
		FileViewSessions:     len(c.funnelViewFile),
		ZipSessions:          len(c.funnelZip),
		TopZIPPaths:          paths,
		NotFoundCount:        c.notFoundCount,
		FailedLoginCount:     c.failedLoginCount,
		TLSHandshakeErrors:   c.tlsHandshakeErrs,
		UnidentifiableRemote: c.unidentifiableRemote,
		NewNormalSessions:    c.newNormalSessions,
		HasServerIncident:    c.HasServerIncident(),
		HasNewNormalSessions: c.HasNewNormalSessions(),
	}
}

func (c *Collector) HasServerIncident() bool {
	return len(c.incidentCounts) > 0
}

func (c *Collector) HasNewNormalSessions() bool {
	return c.seen != nil && c.newNormalSessions > 0
}
