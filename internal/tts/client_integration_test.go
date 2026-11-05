//go:build integration

package tts

import (
	"context"
	"encoding/binary"
	"os"
	"testing"
	"time"
)

func TestIntegrationSynthesize(t *testing.T) {
	url := os.Getenv("TTS_TEST_URL")
	if url == "" {
		t.Skip("TTS_TEST_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	c, err := NewClient(ctx, url, ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	voices, err := c.Voices(ctx)
	if err != nil || len(voices) == 0 {
		t.Fatalf("voices = %v, %v", voices, err)
	}
	res, err := c.Synthesize(ctx, SynthesizeRequest{Text: "This is an integration test.", Voice: voices[0].Name})
	if err != nil {
		t.Fatal(err)
	}
	a := res.Audio
	if len(a) < 44 || string(a[0:4]) != "RIFF" || string(a[8:12]) != "WAVE" {
		t.Fatalf("not a WAV (%d bytes)", len(a))
	}
	if rate := binary.LittleEndian.Uint32(a[24:]); int(rate) != c.Info().SampleRate {
		t.Fatalf("sample rate %d, info says %d", rate, c.Info().SampleRate)
	}
	if len(a) < 44+c.Info().SampleRate {
		t.Fatalf("audio too short: %d bytes", len(a))
	}
}
