package picker

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

func TestEmbeds(t *testing.T) {
	if len(JS) == 0 || len(CSS) == 0 {
		t.Fatal("picker.js or picker.css is empty")
	}
	sum := sha256.Sum256(JS)
	want := "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
	if Hash != want {
		t.Fatalf("Hash = %q, want %q", Hash, want)
	}
	if !strings.HasPrefix(Hash, "sha256-") || len(Hash) != len("sha256-")+44 {
		t.Fatalf("Hash = %q is not a CSP script source", Hash)
	}
}
