package picker

import (
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
)

//go:embed picker.js
var JS []byte

//go:embed picker.css
var CSS []byte

// Hash is the CSP source of the script, which the preview frame's
// Content-Security-Policy allows: 'sha256-<base64>'.
var Hash = func() string {
	sum := sha256.Sum256(JS)
	return "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
}()
