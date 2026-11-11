package badge

import (
	"bytes"
	"compress/gzip"
	"testing"
)

const maxGzipBytes = 25 * 1024

func TestBadgeStaysUnderTheSizeBudget(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(JS)
	zw.Close()
	if buf.Len() > maxGzipBytes {
		t.Fatalf("badge.js is %d bytes gzipped; the budget is %d", buf.Len(), maxGzipBytes)
	}
	t.Logf("badge.js: %d bytes, %d gzipped", len(JS), buf.Len())
}
