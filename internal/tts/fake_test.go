package tts

import (
	"context"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"time"
)

var _ TTSProvider = (*Fake)(nil)

func TestFakeOutputLength(t *testing.T) {
	res, err := NewFake(FakeOptions{}).Synthesize(context.Background(), SynthesizeRequest{Text: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Format != "wav" || string(res.Audio[0:4]) != "RIFF" || string(res.Audio[8:12]) != "WAVE" {
		t.Fatalf("not a WAV: format=%q header=%q", res.Format, res.Audio[:12])
	}
	if rate := binary.LittleEndian.Uint32(res.Audio[24:]); rate != 24000 {
		t.Fatalf("sample rate = %d", rate)
	}
	dataLen := binary.LittleEndian.Uint32(res.Audio[40:])
	if got := time.Duration(dataLen/2) * time.Second / 24000; got != 300*time.Millisecond {
		t.Fatalf("duration = %v, want 300ms", got)
	}
	if len(res.Audio) != 44+int(dataLen) {
		t.Fatalf("len = %d, header says %d", len(res.Audio), 44+dataLen)
	}
}

func TestFakeOverLimit(t *testing.T) {
	f := NewFake(FakeOptions{MaxChars: 3})
	if f.Info().MaxCharsPerRequest != 3 {
		t.Fatal("MaxChars not reflected in Info")
	}
	_, err := f.Synthesize(context.Background(), SynthesizeRequest{Text: strings.Repeat("a", 4)})
	var bad *BadRequestError
	if !errors.As(err, &bad) || bad.Param != "input" || bad.Code != "input_too_long" {
		t.Fatalf("err = %v", err)
	}
	if NewFake(FakeOptions{}).Info().MaxCharsPerRequest != 1000 {
		t.Fatal("default MaxChars should be 1000")
	}
}

func TestFakeErrPassthrough(t *testing.T) {
	want := errors.New("boom")
	_, err := NewFake(FakeOptions{Err: want}).Synthesize(context.Background(), SynthesizeRequest{Text: "x"})
	if !errors.Is(err, want) {
		t.Fatalf("err = %v", err)
	}
}

func TestFakeCancelDuringDelay(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := NewFake(FakeOptions{Delay: 5 * time.Second}).Synthesize(ctx, SynthesizeRequest{Text: "x"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatal("did not return promptly on cancel")
	}
}
