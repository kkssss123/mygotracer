package logparse

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"time"
)

func ParseLine(line []byte) (LogRecord, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(line, &raw); err != nil {
		if !json.Valid(line) {
			return nil, fmt.Errorf("%w: %v", ErrSyntax, err)
		}
		return nil, fmt.Errorf("%w: expected json object: %v", ErrSchema, err)
	}
	if raw == nil {
		return nil, fmt.Errorf("%w: expected json object, got null", ErrSchema)
	}

	rawTime, err := parseRequiredString(raw, "time")
	if err != nil {
		return nil, err
	}
	if _, err := time.Parse(time.RFC3339, rawTime); err != nil {
		return nil, fmt.Errorf("%w: invalid time format: %v", ErrSchema, err)
	}

	level, err := parseLevel(raw)
	if err != nil {
		return nil, err
	}

	msg, err := parseRequiredString(raw, "msg")
	if err != nil {
		return nil, err
	}

	errMsg, err := parseOptionalStringPtr(raw, "error")
	if err != nil {
		return nil, err
	}

	if msg != "http request" {
		return SystemEventLog{
			RawTime: rawTime,
			Level:   level,
			Msg:     msg,
			Err:     errMsg,
		}, nil
	}

	_, hasMethod := raw["method"]
	_, hasPath := raw["path"]
	_, hasStatus := raw["status"]
	if !hasMethod || !hasPath || !hasStatus {
		return nil, fmt.Errorf("%w: incomplete http log field", ErrSchema)
	}

	method, err := parseRequiredString(raw, "method")
	if err != nil {
		return nil, err
	}

	path, err := parseRequiredString(raw, "path")
	if err != nil {
		return nil, err
	}

	status, err := parseStatus(raw)
	if err != nil {
		return nil, err
	}

	durationMs, err := parseDurationMs(raw)
	if err != nil {
		return nil, err
	}

	remote, err := parseOptionalString(raw, "remote")
	if err != nil {
		return nil, err
	}

	return HTTPRequestLog{
		RawTime:    rawTime,
		Level:      level,
		Msg:        msg,
		Method:     method,
		Path:       path,
		Status:     status,
		DurationMs: durationMs,
		Remote:     remote,
		Err:        errMsg,
	}, nil
}

func parseRequiredString(raw map[string]json.RawMessage, key string) (string, error) {
	val, ok := raw[key]
	if !ok {
		return "", fmt.Errorf("%w: %s missing", ErrSchema, key)
	}

	if bytes.Equal(bytes.TrimSpace(val), []byte("null")) {
		return "", fmt.Errorf("%w: %s must not be null", ErrSchema, key)
	}

	var s string
	if err := json.Unmarshal(val, &s); err != nil {
		return "", fmt.Errorf("%w: %s must be string: %v", ErrSchema, key, err)
	}

	return s, nil
}

func parseLevel(raw map[string]json.RawMessage) (Level, error) {
	s, err := parseRequiredString(raw, "level")
	if err != nil {
		return LevelUnknown, err
	}

	switch s {
	case "INFO":
		return Info, nil
	case "WARN":
		return Warn, nil
	case "ERROR":
		return Error, nil
	default:
		return LevelUnknown, fmt.Errorf("%w: unsupported level %q", ErrSchema, s)
	}
}

func parseStatus(raw map[string]json.RawMessage) (int, error) {
	val, _ := raw["status"]
	if bytes.Equal(bytes.TrimSpace(val), []byte("null")) {
		return 0, fmt.Errorf("%w: status must not be null", ErrSchema)
	}

	var s int
	if err := json.Unmarshal(val, &s); err != nil {
		return 0, fmt.Errorf("%w: status must be int: %v", ErrSchema, err)
	}

	if s < 100 || s > 599 {
		return 0, fmt.Errorf("%w: status must be in [100, 599]", ErrSchema)
	}

	return s, nil
}

func parseDurationMs(raw map[string]json.RawMessage) (*float64, error) {
	val, ok := raw["duration_ms"]
	if !ok {
		return nil, nil
	}

	if bytes.Equal(bytes.TrimSpace(val), []byte("null")) {
		return nil, fmt.Errorf("%w: duration_ms must not be null", ErrSchema)
	}

	var d float64
	if err := json.Unmarshal(val, &d); err != nil {
		return nil, fmt.Errorf("%w: duration_ms must be number: %v", ErrSchema, err)
	}

	if math.IsNaN(d) || math.IsInf(d, 0) || d < 0 {
		return nil, fmt.Errorf("%w: duration_ms must be non-negative finite number", ErrSchema)
	}

	return &d, nil
}

func parseOptionalString(raw map[string]json.RawMessage, key string) (string, error) {
	ptr, err := parseOptionalStringPtr(raw, key)
	if err != nil || ptr == nil {
		return "", err
	}
	return *ptr, nil
}

func parseOptionalStringPtr(raw map[string]json.RawMessage, key string) (*string, error) {
	val, ok := raw[key]
	if !ok {
		return nil, nil
	}

	if bytes.Equal(bytes.TrimSpace(val), []byte("null")) {
		return nil, fmt.Errorf("%w: %s must not be null", ErrSchema, key)
	}

	var s string
	if err := json.Unmarshal(val, &s); err != nil {
		return nil, fmt.Errorf("%w: %s must be string: %v", ErrSchema, key, err)
	}

	return &s, nil
}
