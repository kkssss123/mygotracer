package logparse

import (
	"errors"
)

type Level int

const (
	LevelUnknown Level = iota
	Info
	Warn
	Error
)

func (l Level) String() string {
	switch l {
	case Info:
		return "INFO"
	case Warn:
		return "WARN"
	case Error:
		return "ERROR"
	default:
		return "UNKNOWN"
	}
}

var (
	ErrSyntax = errors.New("invalid json syntax")
	ErrSchema = errors.New("invalid log schema")
)

type LogRecord interface {
	Time() string
	RecordLevel() Level
	Message() string
	RecordError() *string
}

type SystemEventLog struct {
	RawTime string
	Level   Level
	Msg     string
	Err     *string
}

func (s SystemEventLog) Time() string         { return s.RawTime }
func (s SystemEventLog) RecordLevel() Level   { return s.Level }
func (s SystemEventLog) Message() string      { return s.Msg }
func (s SystemEventLog) RecordError() *string { return s.Err }

type HTTPRequestLog struct {
	RawTime    string
	Level      Level
	Msg        string
	Method     string
	Path       string
	Status     int
	DurationMs *float64
	Remote     string
	Err        *string
}

func (h HTTPRequestLog) Time() string         { return h.RawTime }
func (h HTTPRequestLog) RecordLevel() Level   { return h.Level }
func (h HTTPRequestLog) Message() string      { return h.Msg }
func (h HTTPRequestLog) RecordError() *string { return h.Err }
