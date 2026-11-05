package tts

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const readyBody = `{"status":"ready","engine":"kokoro","model":"kokoro-82m","in_flight":0,"queue_depth":0,"threads":4,"max_chars_per_request":1000,"sample_rate":24000,"error":null}`

func init() { pollInterval = 10 * time.Millisecond }

func sidecar(t *testing.T, speech http.HandlerFunc) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(readyBody)) })
	mux.HandleFunc("/v1/voices", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"name":"af_heart","fingerprint":"abc"}]`))
	})
	if speech != nil {
		mux.HandleFunc("/v1/audio/speech", speech)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func newClient(t *testing.T, url string, opts ClientOptions) *Client {
	t.Helper()
	c, err := NewClient(context.Background(), url, opts)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func sidecarError(w http.ResponseWriter, status int, param, code string) {
	if status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "5")
	}
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{
		"message": "boom", "type": "x", "param": param, "code": code,
	}})
}

func TestNewClientReadyFillsInfo(t *testing.T) {
	c := newClient(t, sidecar(t, nil).URL+"/", ClientOptions{})
	want := Info{Name: "kokoro", Model: "kokoro-82m", Format: "wav", MaxCharsPerRequest: 1000, SampleRate: 24000}
	if c.Info() != want {
		t.Fatalf("info = %+v", c.Info())
	}
	if c.timeout != 60*time.Second {
		t.Fatalf("timeout = %v", c.timeout)
	}
	voices, err := c.Voices(context.Background())
	if err != nil || len(voices) != 1 || voices[0] != (Voice{"af_heart", "abc"}) {
		t.Fatalf("voices = %v, %v", voices, err)
	}
}

func TestNewClientEngineTimeoutAndOverride(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Replace(readyBody, `"kokoro"`, `"chatterbox"`, 1)))
	}))
	defer srv.Close()
	if c := newClient(t, srv.URL, ClientOptions{}); c.timeout != 300*time.Second {
		t.Fatalf("chatterbox timeout = %v", c.timeout)
	}
	if c := newClient(t, srv.URL, ClientOptions{Timeout: time.Second}); c.timeout != time.Second {
		t.Fatalf("override timeout = %v", c.timeout)
	}
}

func TestNewClientWaitsWhileLoading(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(`{"status":"loading","engine":null,"error":null}`))
			return
		}
		w.Write([]byte(readyBody))
	}))
	defer srv.Close()
	newClient(t, srv.URL, ClientOptions{})
	if calls.Load() != 3 {
		t.Fatalf("health calls = %d", calls.Load())
	}
}

func TestNewClientFailedReturnsAtOnce(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"status":"failed","error":"RuntimeError: no cached voices; run paasiv-fetch"}`))
	}))
	defer srv.Close()
	_, err := NewClient(context.Background(), srv.URL, ClientOptions{})
	if err == nil || !strings.Contains(err.Error(), "no cached voices") {
		t.Fatalf("err = %v", err)
	}
}

func TestNewClientGivesUpWhenContextEnds(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := NewClient(ctx, "http://127.0.0.1:1", ClientOptions{})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

func TestSynthesizeSendsBodyAndReturnsAudio(t *testing.T) {
	var got map[string]any
	srv := sidecar(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("method=%s content-type=%s", r.Method, r.Header.Get("Content-Type"))
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "audio/wav")
		w.Write([]byte("RIFFdata"))
	})
	res, err := newClient(t, srv.URL, ClientOptions{}).Synthesize(context.Background(), SynthesizeRequest{Text: "hi"})
	if err != nil || string(res.Audio) != "RIFFdata" || res.Format != "wav" {
		t.Fatalf("res = %q %q, err = %v", res.Audio, res.Format, err)
	}
	want := map[string]any{"input": "hi", "speed": 1.0}
	if len(got) != len(want) || got["input"] != want["input"] || got["speed"] != want["speed"] {
		t.Fatalf("body = %v, want %v (no model, no empty voice)", got, want)
	}
}

func TestSynthesizeErrorMapping(t *testing.T) {
	cases := []struct {
		name    string
		handler http.HandlerFunc
		check   func(error) bool
	}{
		{"not ready", func(w http.ResponseWriter, r *http.Request) {
			sidecarError(w, 503, "", "not_ready")
		}, func(err error) bool { return errors.Is(err, ErrNotReady) }},
		{"overloaded", func(w http.ResponseWriter, r *http.Request) {
			sidecarError(w, 503, "", "overloaded")
		}, func(err error) bool {
			var o *OverloadedError
			return errors.Is(err, ErrOverloaded) && errors.As(err, &o) && o.RetryAfter == 5*time.Second
		}},
		{"bad request", func(w http.ResponseWriter, r *http.Request) {
			sidecarError(w, 400, "voice", "voice_not_found")
		}, func(err error) bool {
			var b *BadRequestError
			return errors.As(err, &b) && b.Param == "voice" && b.Code == "voice_not_found" && b.Message == "boom"
		}},
		{"server error", func(w http.ResponseWriter, r *http.Request) {
			sidecarError(w, 500, "", "")
		}, func(err error) bool {
			var u *UpstreamError
			return errors.As(err, &u) && u.Status == 500
		}},
		{"non-JSON body cut to 512 bytes", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(502)
			w.Write([]byte(strings.Repeat("x", 2000)))
		}, func(err error) bool {
			var u *UpstreamError
			return errors.As(err, &u) && u.Status == 502 && len(u.Body) == 512
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newClient(t, sidecar(t, tc.handler).URL, ClientOptions{})
			_, err := c.Synthesize(context.Background(), SynthesizeRequest{Text: "hi"})
			if !tc.check(err) {
				t.Fatalf("err = %#v", err)
			}
		})
	}
}

func TestSynthesizeResponseTooLarge(t *testing.T) {
	srv := sidecar(t, func(w http.ResponseWriter, r *http.Request) { w.Write(make([]byte, 1001)) })
	c := newClient(t, srv.URL, ClientOptions{MaxResponseBytes: 1000})
	if _, err := c.Synthesize(context.Background(), SynthesizeRequest{Text: "hi"}); !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

func TestSynthesizeTimeoutNamesEndpoint(t *testing.T) {
	release := make(chan struct{})
	srv := sidecar(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	defer close(release)
	c := newClient(t, srv.URL, ClientOptions{Timeout: 50 * time.Millisecond})
	_, err := c.Synthesize(context.Background(), SynthesizeRequest{Text: "hi"})
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), srv.URL+"/v1/audio/speech") || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v", err)
	}
}

func TestSynthesizeCallerCancel(t *testing.T) {
	srv := sidecar(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	})
	c := newClient(t, srv.URL, ClientOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	_, err := c.Synthesize(ctx, SynthesizeRequest{Text: "hi"})
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v", err)
	}
}

func TestHealthReturnsBodyForAnyStatus(t *testing.T) {
	var busy atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if busy.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(`{"status":"failed","engine":"kokoro","error":"oom","in_flight":1,"queue_depth":2,"threads":4}`))
			return
		}
		w.Write([]byte(readyBody))
	}))
	defer srv.Close()
	c := newClient(t, srv.URL, ClientOptions{})
	busy.Store(true)
	h, err := c.Health(context.Background())
	want := Health{Status: "failed", Engine: "kokoro", Error: "oom", InFlight: 1, QueueDepth: 2, Threads: 4}
	if err != nil || h != want {
		t.Fatalf("health = %+v, %v", h, err)
	}
}

func TestHealthNonJSONIsError(t *testing.T) {
	var proxy atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if proxy.Load() {
			w.WriteHeader(http.StatusBadGateway)
			w.Write([]byte("<html>bad gateway</html>"))
			return
		}
		w.Write([]byte(readyBody))
	}))
	defer srv.Close()
	c := newClient(t, srv.URL, ClientOptions{})
	proxy.Store(true)
	if _, err := c.Health(context.Background()); err == nil {
		t.Fatal("want error for non-JSON body")
	}
}

func TestVoicesNotReady(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.Write([]byte(readyBody))
			return
		}
		sidecarError(w, 503, "", "not_ready")
	}))
	defer srv.Close()
	c := newClient(t, srv.URL, ClientOptions{})
	if _, err := c.Voices(context.Background()); !errors.Is(err, ErrNotReady) {
		t.Fatalf("err = %v", err)
	}
}
