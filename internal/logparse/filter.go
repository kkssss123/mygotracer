package logparse

import (
	"net/url"
	"strings"
	"time"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

type Filter struct {
	MinLevel    Level
	Status      *int
	PathKeyword *string
	ErrorsOnly  bool
	SlowMs      *float64
	Since       *time.Time
}

func (f Filter) Matches(rec LogRecord) bool {
	if f.Since != nil && rec.ParsedTime().Before(*f.Since) {
		return false
	}

	if f.MinLevel != LevelUnknown && rec.RecordLevel() < f.MinLevel {
		return false
	}

	if f.ErrorsOnly && rec.RecordError() == nil {
		return false
	}

	if f.Status != nil || f.PathKeyword != nil || f.SlowMs != nil {
		r, ok := rec.(HTTPRequestLog)
		if !ok {
			return false
		}

		if f.Status != nil && r.Status != *f.Status {
			return false
		}

		if f.PathKeyword != nil && !matchPath(r.Path, *f.PathKeyword) {
			return false
		}

		if f.SlowMs != nil && (r.DurationMs == nil || *r.DurationMs < *f.SlowMs) {
			return false
		}
	}

	return true
}

func matchPath(p, k string) bool {
	fp := normalizeFold(DecodePath(p))
	fk := normalizeFold(k)
	return strings.Contains(fp, fk)
}

func normalizeFold(s string) string {
	return cases.Fold().String(norm.NFC.String(s))
}

func DecodePath(p string) string {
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
