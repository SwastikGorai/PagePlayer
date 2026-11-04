package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/config"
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
	s := &signer{
		endpoint: strings.TrimRight(cfg.S3Endpoint, "/"),
		region:   cfg.S3Region,
		bucket:   cfg.S3Bucket,
		keyID:    cfg.S3AccessKeyID,
		secret:   cfg.S3SecretAccessKey.Reveal(),
	}
	nonce := make([]byte, 8)
	_, _ = rand.Read(nonce)
	key := "blobcheck/" + hex.EncodeToString(nonce) + ".txt"
	body := []byte("pageplayer blobcheck " + time.Now().UTC().Format(time.RFC3339))

	if code, msg, err := s.do(http.MethodPut, key, body, true); err != nil || code != 200 {
		return fmt.Errorf("PUT %s with the app key: status %d %v %s", key, code, err, msg)
	}
	fmt.Println("ok   PUT with the app key")

	code, got, err := s.do(http.MethodGet, key, nil, true)
	if err != nil || code != 200 || got != string(body) {
		return fmt.Errorf("GET %s with the app key: status %d %v, body %q", key, code, err, got)
	}
	fmt.Println("ok   GET with the app key returns the same bytes")

	code, _, err = s.do(http.MethodGet, key, nil, false)
	if err != nil || code < 400 {
		return fmt.Errorf("unsigned GET was not refused: status %d %v", code, err)
	}
	fmt.Printf("ok   unsigned GET refused (%d)\n", code)

	if code, msg, err := s.do(http.MethodDelete, key, nil, true); err != nil || code >= 300 {
		return fmt.Errorf("DELETE %s: status %d %v %s", key, code, err, msg)
	}
	fmt.Println("ok   DELETE with the app key")
	return nil
}

type signer struct {
	endpoint, region, bucket, keyID, secret string
}

func (s *signer) do(method, key string, body []byte, sign bool) (int, string, error) {
	u, err := url.Parse(s.endpoint + "/" + s.bucket + "/" + key)
	if err != nil {
		return 0, "", err
	}
	req, err := http.NewRequest(method, u.String(), bytes.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	if sign {
		s.sign(req, body, time.Now().UTC())
	}
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	return resp.StatusCode, string(b), nil
}

func (s *signer) sign(req *http.Request, body []byte, now time.Time) {
	amzDate := now.Format("20060102T150405Z")
	day := now.Format("20060102")
	payloadHash := sha256Hex(body)

	req.Header.Set("Host", req.URL.Host)
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalHeaders := "host:" + req.URL.Host + "\n" +
		"x-amz-content-sha256:" + payloadHash + "\n" +
		"x-amz-date:" + amzDate + "\n"
	canonicalRequest := strings.Join([]string{
		req.Method,
		req.URL.EscapedPath(),
		req.URL.RawQuery,
		canonicalHeaders,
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
