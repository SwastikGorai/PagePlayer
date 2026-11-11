package store

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var ErrNotFound = errors.New("blob: not found")

type BlobInfo struct {
	Size int64
	ETag string
}

type GetOptions struct {
	Range       string
	IfNoneMatch string
}

type Object struct {
	Body         io.ReadCloser
	Status       int
	Size         int64
	ContentRange string
	ContentType  string
	ETag         string
}

type BlobStore interface {
	Put(ctx context.Context, key string, data []byte, contentType string) error
	Get(ctx context.Context, key string, opts GetOptions) (*Object, error)
	Head(ctx context.Context, key string) (BlobInfo, error)
	Delete(ctx context.Context, key string) error
}

var validKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,511}$`)

func ValidKey(key string) error {
	if !validKey.MatchString(key) || strings.Contains(key, "..") || strings.Contains(key, "//") {
		return fmt.Errorf("blob: invalid key %q", key)
	}
	return nil
}

func ReadAll(ctx context.Context, s BlobStore, key string) ([]byte, error) {
	obj, err := s.Get(ctx, key, GetOptions{})
	if err != nil {
		return nil, err
	}
	defer obj.Body.Close()
	return io.ReadAll(obj.Body)
}

type memObject struct {
	data        []byte
	contentType string
	etag        string
}

type Mem struct {
	mu      sync.Mutex
	objects map[string]memObject
}

func NewMem() *Mem {
	return &Mem{objects: map[string]memObject{}}
}

func (m *Mem) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.objects)
}

func (m *Mem) Put(_ context.Context, key string, data []byte, contentType string) error {
	if err := ValidKey(key); err != nil {
		return err
	}
	sum := md5.Sum(data)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[key] = memObject{bytes.Clone(data), contentType, `"` + hex.EncodeToString(sum[:]) + `"`}
	return nil
}

func (m *Mem) lookup(key string) (memObject, error) {
	if err := ValidKey(key); err != nil {
		return memObject{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.objects[key]
	if !ok {
		return memObject{}, ErrNotFound
	}
	return o, nil
}

func (m *Mem) Head(_ context.Context, key string) (BlobInfo, error) {
	o, err := m.lookup(key)
	return BlobInfo{Size: int64(len(o.data)), ETag: o.etag}, err
}

func (m *Mem) Get(_ context.Context, key string, opts GetOptions) (*Object, error) {
	o, err := m.lookup(key)
	if err != nil {
		return nil, err
	}
	obj := &Object{Status: http.StatusOK, ContentType: o.contentType, ETag: o.etag}
	data := o.data
	size := int64(len(data))
	switch {
	case opts.IfNoneMatch != "" && opts.IfNoneMatch == o.etag:
		obj.Status, data = http.StatusNotModified, nil
	case opts.Range != "":
		start, end, ok := parseRange(opts.Range, size)
		if !ok {
			obj.Status, data = http.StatusRequestedRangeNotSatisfiable, nil
			obj.ContentRange = fmt.Sprintf("bytes */%d", size)
			break
		}
		obj.Status, data = http.StatusPartialContent, data[start:end+1]
		obj.ContentRange = fmt.Sprintf("bytes %d-%d/%d", start, end, size)
	}
	obj.Size = int64(len(data))
	obj.Body = io.NopCloser(bytes.NewReader(data))
	return obj, nil
}

func (m *Mem) Delete(_ context.Context, key string) error {
	if err := ValidKey(key); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objects, key)
	return nil
}

func parseRange(header string, size int64) (start, end int64, ok bool) {
	spec, found := strings.CutPrefix(header, "bytes=")
	a, b, hasDash := strings.Cut(spec, "-")
	if !found || !hasDash || size == 0 {
		return 0, 0, false
	}
	if a == "" {
		n, err := strconv.ParseInt(b, 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false
		}
		return max(size-n, 0), size - 1, true
	}
	start, err := strconv.ParseInt(a, 10, 64)
	if err != nil || start < 0 || start >= size {
		return 0, 0, false
	}
	end = size - 1
	if b != "" {
		e, err := strconv.ParseInt(b, 10, 64)
		if err != nil || e < start {
			return 0, 0, false
		}
		end = min(e, end)
	}
	return start, end, true
}
