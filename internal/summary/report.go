package summary

import (
	"io"
	"time"

	"github.com/kkssss123/mygotracer/internal/logparse"
)

func WriteReport(w io.Writer, stats logparse.StreamSummary, res Result, seenEnabled bool, now time.Time) error {
	return nil
}
