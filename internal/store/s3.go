package store

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/config"
)

type S3 struct {
	base   *url.URL
	region string
	keyID  string
	secret string
	http   *http.Client
}

var _ BlobStore = (*S3)(nil)

func NewS3(cfg *config.Config) (*S3, error) {
	u, err := url.Parse(strings.TrimRight(cfg.S3Endpoint, "/"))
	if err != nil {
		return nil, err
	}
	if cfg.S3ForcePathStyle {
		u.Path += "/" + cfg.S3Bucket
	} else {
		u.Host = cfg.S3Bucket + "." + u.Host
	}
	return &S3{
		base:   u,
		region: cfg.S3Region,
		keyID:  cfg.S3AccessKeyID,
		secret: cfg.S3SecretAccessKey.Reveal(),
		http: &http.Client{Transport: &http.Transport{
			ResponseHeaderTimeout: 30 * time.Second,
			MaxIdleConnsPerHost:   16,
		}},
	}, nil
}

func (s *S3) URL(key string) string {
	return s.base.String() + "/" + key
}

func (s *S3) do(ctx context.Context, method, key string, body []byte, headers map[string]string) (*http.Response, error) {
	if err := ValidKey(key); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, s.URL(key), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	s.sign(req, body, time.Now().UTC())
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("blob: %s %s: %w", method, key, err)
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return nil, ErrNotFound
	}
	if resp.StatusCode >= 400 && resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		resp.Body.Close()
		return nil, fmt.Errorf("blob: %s %s: status %d: %s", method, key, resp.StatusCode, bytes.TrimSpace(msg))
	}
	return resp, nil
}

func (s *S3) Put(ctx context.Context, key string, data []byte, contentType string) error {
	resp, err := s.do(ctx, http.MethodPut, key, data, map[string]string{"Content-Type": contentType})
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func (s *S3) Get(ctx context.Context, key string, opts GetOptions) (*Object, error) {
	resp, err := s.do(ctx, http.MethodGet, key, nil, map[string]string{"Range": opts.Range, "If-None-Match": opts.IfNoneMatch})
	if err != nil {
		return nil, err
	}
	return &Object{
		Body:         resp.Body,
		Status:       resp.StatusCode,
		Size:         resp.ContentLength,
		ContentRange: resp.Header.Get("Content-Range"),
		ContentType:  resp.Header.Get("Content-Type"),
		ETag:         resp.Header.Get("ETag"),
	}, nil
}

func (s *S3) Head(ctx context.Context, key string) (BlobInfo, error) {
	resp, err := s.do(ctx, http.MethodHead, key, nil, nil)
	if err != nil {
		return BlobInfo{}, err
	}
	resp.Body.Close()
	return BlobInfo{Size: resp.ContentLength, ETag: resp.Header.Get("ETag")}, nil
}

func (s *S3) Delete(ctx context.Context, key string) error {
	resp, err := s.do(ctx, http.MethodDelete, key, nil, nil)
	if err == ErrNotFound {
		return nil
	}
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func (s *S3) sign(req *http.Request, body []byte, now time.Time) {
	amzDate := now.Format("20060102T150405Z")
	day := now.Format("20060102")
	payloadHash := sha256Hex(body)

	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := strings.Join([]string{
		req.Method,
		req.URL.EscapedPath(),
		req.URL.RawQuery,
		"host:" + req.URL.Host + "\n" +
			"x-amz-content-sha256:" + payloadHash + "\n" +
			"x-amz-date:" + amzDate + "\n",
		signedHeaders,
		payloadHash,
	}, "\n")

	scope := day + "/" + s.region + "/s3/aws4_request"
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + sha256Hex([]byte(canonicalRequest))

	k := hmacSHA256([]byte("AWS4"+s.secret), day)
	k = hmacSHA256(k, s.region)
	k = hmacSHA256(k, "s3")
	k = hmacSHA256(k, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(k, stringToSign))

	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		s.keyID, scope, signedHeaders, signature))
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}
