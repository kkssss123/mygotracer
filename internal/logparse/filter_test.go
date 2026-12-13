package logparse

import (
	"testing"
	"time"
)

func TestFilterMatches(t *testing.T) {
	baseSys := SystemEventLog{
		RawTime: "2026-12-06T12:00:00+09:00",
		Level:   Info,
		Msg:     "Server started",
	}

	baseHTTP := HTTPRequestLog{
		RawTime:    "2026-12-06T12:00:01+09:00",
		Level:      Warn,
		Msg:        "http request",
		Method:     "GET",
		Path:       "/api/files?path=%ED%95%9C%EA%B8%80%20%ED%8C%8C%EC%9D%BC.txt",
		Status:     404,
		DurationMs: new(150.0),
		Remote:     "127.0.0.1:5000",
		Err:        new("file not found"),
	}

	sinceCutoff := time.Date(2026, 12, 13, 2, 43, 1, 0, time.FixedZone("KST", 9*3600))

	tests := []struct {
		name   string
		filter Filter
		rec    LogRecord
		want   bool
	}{
		{
			name:   "empty filter passes system event",
			filter: Filter{},
			rec:    baseSys,
			want:   true,
		},
		{
			name:   "empty filter passes http request",
			filter: Filter{},
			rec:    baseHTTP,
			want:   true,
		},
		{
			name:   "level filter passes equal level",
			filter: Filter{MinLevel: Warn},
			rec:    baseHTTP,
			want:   true,
		},
		{
			name:   "level filter passes higher level",
			filter: Filter{MinLevel: Warn},
			rec:    SystemEventLog{Level: Error, Msg: "panic recovered"},
			want:   true,
		},
		{
			name:   "level filter rejects lower level",
			filter: Filter{MinLevel: Warn},
			rec:    baseSys,
			want:   false,
		},
		{
			name:   "level filter rejects unknown level",
			filter: Filter{MinLevel: Info},
			rec:    SystemEventLog{Level: LevelUnknown, Msg: "unknown"},
			want:   false,
		},
		{
			name:   "status filter passes matching http status",
			filter: Filter{Status: new(404)},
			rec:    baseHTTP,
			want:   true,
		},
		{
			name:   "status filter rejects non-matching http status",
			filter: Filter{Status: new(500)},
			rec:    baseHTTP,
			want:   false,
		},
		{
			name:   "status filter rejects system event",
			filter: Filter{Status: new(200)},
			rec:    baseSys,
			want:   false,
		},
		{
			name:   "errors-only passes non-empty error on system event",
			filter: Filter{ErrorsOnly: true},
			rec:    SystemEventLog{Level: Error, Msg: "panic recovered", Err: new("boom")},
			want:   true,
		},
		{
			name:   "errors-only passes empty string error on system event",
			filter: Filter{ErrorsOnly: true},
			rec:    SystemEventLog{Level: Warn, Msg: "warn", Err: new("")},
			want:   true,
		},
		{
			name:   "errors-only passes empty string error on http request",
			filter: Filter{ErrorsOnly: true},
			rec:    HTTPRequestLog{Level: Warn, Msg: "http request", Method: "GET", Path: "/", Status: 400, Err: new("")},
			want:   true,
		},
		{
			name:   "errors-only rejects missing error on system event",
			filter: Filter{ErrorsOnly: true},
			rec:    baseSys,
			want:   false,
		},
		{
			name:   "errors-only rejects missing error on http request",
			filter: Filter{ErrorsOnly: true},
			rec:    HTTPRequestLog{Level: Error, Msg: "http request", Method: "GET", Path: "/", Status: 500},
			want:   false,
		},
		{
			name:   "slow filter passes duration equal to threshold",
			filter: Filter{SlowMs: new(150.0)},
			rec:    baseHTTP, // DurationMs: 150.0
			want:   true,
		},
		{
			name:   "slow filter passes duration greater than threshold",
			filter: Filter{SlowMs: new(100.0)},
			rec:    baseHTTP,
			want:   true,
		},
		{
			name:   "slow filter passes zero threshold with zero duration",
			filter: Filter{SlowMs: new(0.0)},
			rec:    HTTPRequestLog{Level: Info, Msg: "http request", Method: "GET", Path: "/", Status: 200, DurationMs: new(0.0)},
			want:   true,
		},
		{
			name:   "slow filter rejects duration below threshold",
			filter: Filter{SlowMs: new(150.1)},
			rec:    baseHTTP,
			want:   false,
		},
		{
			name:   "slow filter rejects missing duration_ms",
			filter: Filter{SlowMs: new(0.0)},
			rec:    HTTPRequestLog{Level: Info, Msg: "http request", Method: "GET", Path: "/", Status: 200},
			want:   false,
		},
		{
			name:   "slow filter rejects system event",
			filter: Filter{SlowMs: new(0.0)},
			rec:    baseSys,
			want:   false,
		},
		{
			name:   "path filter matches percent-decoded path and query",
			filter: Filter{PathKeyword: new("한글 파일")},
			rec:    baseHTTP,
			want:   true,
		},
		{
			name:   "path filter does not url-decode keyword",
			filter: Filter{PathKeyword: new("%20")},
			rec:    HTTPRequestLog{Level: Info, Msg: "http request", Method: "GET", Path: "/api/files?q=a%20b", Status: 200},
			want:   false,
		},
		{
			name:   "path filter matches literal percent when decoded path still contains it",
			filter: Filter{PathKeyword: new("100%")},
			rec:    HTTPRequestLog{Level: Info, Msg: "http request", Method: "GET", Path: "/discount/100%25", Status: 200},
			want:   true,
		},
		{
			name:   "path filter normalizes NFD path against NFC keyword",
			filter: Filter{PathKeyword: new("한글")},
			rec: HTTPRequestLog{
				Level:  Info,
				Msg:    "http request",
				Method: "GET",
				Path:   "/files/\u1112\u1161\u11ab\u1100\u1173\u11af.txt",
				Status: 200,
			},
			want: true,
		},
		{
			name:   "path filter normalizes NFC path against NFD keyword",
			filter: Filter{PathKeyword: new("\u1112\u1161\u11ab\u1100\u1173\u11af")},
			rec: HTTPRequestLog{
				Level:  Info,
				Msg:    "http request",
				Method: "GET",
				Path:   "/files/한글.txt",
				Status: 200,
			},
			want: true,
		},
		{
			name:   "path filter performs unicode case folding",
			filter: Filter{PathKeyword: new("café")},
			rec: HTTPRequestLog{
				Level:  Info,
				Msg:    "http request",
				Method: "GET",
				Path:   "/menu/CAF\u00c9", // CAFÉ
				Status: 200,
			},
			want: true,
		},
		{
			name:   "empty path keyword passes http request",
			filter: Filter{PathKeyword: new("")},
			rec:    baseHTTP,
			want:   true,
		},
		{
			name:   "empty path keyword still rejects system event",
			filter: Filter{PathKeyword: new("")},
			rec:    baseSys,
			want:   false,
		},
		{
			name: "combined filter passes when all conditions match",
			filter: Filter{
				MinLevel:    Warn,
				Status:      new(404),
				PathKeyword: new("한글"),
				ErrorsOnly:  true,
				SlowMs:      new(100.0),
			},
			rec:  baseHTTP,
			want: true,
		},
		{
			name: "combined filter rejects when any single condition fails",
			filter: Filter{
				MinLevel:    Warn,
				Status:      new(404),
				PathKeyword: new("한글"),
				ErrorsOnly:  true,
				SlowMs:      new(200.0), // 150.0 < 200.0
			},
			rec:  baseHTTP,
			want: false,
		},
		{
			name:   "since filter rejects record before boundary",
			filter: Filter{Since: &sinceCutoff},
			rec: SystemEventLog{
				RawTime:   "2026-12-13T02:43:00.9999999+09:00",
				Timestamp: sinceCutoff.Add(-time.Nanosecond),
				Level:     Info,
				Msg:       "before cutoff",
			},
			want: false,
		},
		{
			name:   "since filter passes record at exact boundary",
			filter: Filter{Since: &sinceCutoff},
			rec: HTTPRequestLog{
				RawTime:   "2026-12-13T02:43:01+09:00",
				Timestamp: sinceCutoff,
				Level:     Info,
				Msg:       "http request",
				Method:    "GET",
				Path:      "/",
				Status:    200,
			},
			want: true,
		},
		{
			name:   "since filter passes record after boundary",
			filter: Filter{Since: &sinceCutoff},
			rec: HTTPRequestLog{
				RawTime:   "2026-12-13T02:43:01.0000001+09:00",
				Timestamp: sinceCutoff.Add(time.Nanosecond),
				Level:     Info,
				Msg:       "http request",
				Method:    "GET",
				Path:      "/",
				Status:    200,
			},
			want: true,
		},
		{
			name:   "since filter combines with other filters via AND",
			filter: Filter{Since: &sinceCutoff, Status: new(404)},
			rec: HTTPRequestLog{
				RawTime:   "2026-12-13T02:43:01+09:00",
				Timestamp: sinceCutoff,
				Level:     Warn,
				Msg:       "http request",
				Method:    "GET",
				Path:      "/missing",
				Status:    404,
			},
			want: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.filter.Matches(tc.rec); got != tc.want {
				t.Errorf("Filter.Matches() = %v, want %v", got, tc.want)
			}
		})
	}
}
