package badge

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
)

//go:embed badge.js
var JS []byte

var ETag = func() string {
	sum := sha256.Sum256(JS)
	return `"` + hex.EncodeToString(sum[:8]) + `"`
}()
