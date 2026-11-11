package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/config"
	"github.com/SwastikGorai/PagePlayer/internal/store"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "blobcheck: FAIL:", err)
		os.Exit(1)
	}
	fmt.Println("blobcheck: PASS")
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	s, err := store.NewS3(cfg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	nonce := make([]byte, 8)
	_, _ = rand.Read(nonce)
	key := "blobcheck/" + hex.EncodeToString(nonce) + ".txt"
	body := []byte("pageplayer blobcheck " + time.Now().UTC().Format(time.RFC3339))

	if err := s.Put(ctx, key, body, "text/plain"); err != nil {
		return fmt.Errorf("PUT with the app key: %w", err)
	}
	fmt.Println("ok   PUT with the app key")

	got, err := store.ReadAll(ctx, s, key)
	if err != nil || !bytes.Equal(got, body) {
		return fmt.Errorf("GET right after PUT: %v, body %q", err, got)
	}
	fmt.Println("ok   GET right after PUT returns the same bytes")

	info, err := s.Head(ctx, key)
	if err != nil || info.Size != int64(len(body)) {
		return fmt.Errorf("HEAD: %v, size %d, want %d", err, info.Size, len(body))
	}
	fmt.Println("ok   HEAD returns the size")

	obj, err := s.Get(ctx, key, store.GetOptions{Range: "bytes=5-14"})
	if err != nil {
		return fmt.Errorf("ranged GET: %w", err)
	}
	part, _ := io.ReadAll(obj.Body)
	obj.Body.Close()
	if obj.Status != http.StatusPartialContent || !bytes.Equal(part, body[5:15]) {
		return fmt.Errorf("ranged GET: status %d, body %q, want %q", obj.Status, part, body[5:15])
	}
	fmt.Println("ok   ranged GET returns exactly the requested bytes")

	obj, err = s.Get(ctx, key, store.GetOptions{IfNoneMatch: info.ETag})
	if err != nil {
		return fmt.Errorf("conditional GET: %w", err)
	}
	obj.Body.Close()
	if obj.Status != http.StatusNotModified {
		return fmt.Errorf("conditional GET with the object's ETag: status %d, want 304", obj.Status)
	}
	fmt.Println("ok   GET with a matching If-None-Match returns 304")

	resp, err := http.Get(s.URL(key))
	if err != nil {
		return fmt.Errorf("unsigned GET: %w", err)
	}
	resp.Body.Close()
	if resp.StatusCode < 400 {
		return fmt.Errorf("unsigned GET was not refused: status %d", resp.StatusCode)
	}
	fmt.Printf("ok   unsigned GET refused (%d)\n", resp.StatusCode)

	if err := s.Delete(ctx, key); err != nil {
		return fmt.Errorf("DELETE: %w", err)
	}
	if _, err := s.Head(ctx, key); err != store.ErrNotFound {
		return fmt.Errorf("HEAD after DELETE: %v, want not found", err)
	}
	fmt.Println("ok   DELETE with the app key")
	return nil
}
