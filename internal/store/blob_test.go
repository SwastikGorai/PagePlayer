package store

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
)

func TestMemBlobStore(t *testing.T) {
	ctx := context.Background()
	m := NewMem()
	if err := m.Put(ctx, "a/b.mp3", []byte("0123456789"), "audio/mpeg"); err != nil {
		t.Fatal(err)
	}
	info, err := m.Head(ctx, "a/b.mp3")
	if err != nil || info.Size != 10 || info.ETag == "" {
		t.Fatalf("head = %+v, %v", info, err)
	}
	read := func(opts GetOptions) (int, string, string) {
		obj, err := m.Get(ctx, "a/b.mp3", opts)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(obj.Body)
		return obj.Status, string(b), obj.ContentRange
	}
	if s, b, _ := read(GetOptions{}); s != http.StatusOK || b != "0123456789" {
		t.Fatal(s, b)
	}
	if s, b, cr := read(GetOptions{Range: "bytes=2-4"}); s != http.StatusPartialContent || b != "234" || cr != "bytes 2-4/10" {
		t.Fatal(s, b, cr)
	}
	if s, b, _ := read(GetOptions{Range: "bytes=7-"}); s != http.StatusPartialContent || b != "789" {
		t.Fatal(s, b)
	}
	if s, b, _ := read(GetOptions{Range: "bytes=-2"}); s != http.StatusPartialContent || b != "89" {
		t.Fatal(s, b)
	}
	if s, _, _ := read(GetOptions{Range: "bytes=50-"}); s != http.StatusRequestedRangeNotSatisfiable {
		t.Fatal(s)
	}
	if s, b, _ := read(GetOptions{IfNoneMatch: info.ETag}); s != http.StatusNotModified || b != "" {
		t.Fatal(s, b)
	}
	if err := m.Delete(ctx, "a/b.mp3"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Head(ctx, "a/b.mp3"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
	if err := m.Delete(ctx, "a/b.mp3"); err != nil {
		t.Fatalf("deleting a missing blob must not fail: %v", err)
	}
}

func TestKeyValidation(t *testing.T) {
	for _, k := range []string{"", "/a", "a/../b", "a//b", "a b", "a?x=1", "a\n"} {
		if ValidKey(k) == nil {
			t.Errorf("key %q accepted", k)
		}
		if err := NewMem().Put(context.Background(), k, nil, ""); err == nil {
			t.Errorf("put with key %q accepted", k)
		}
	}
	if err := ValidKey("seg/site/abc/def.mp3"); err != nil {
		t.Fatal(err)
	}
}
