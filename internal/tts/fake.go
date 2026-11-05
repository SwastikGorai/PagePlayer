// Fake is an in-memory TTSProvider for tests: no model, no network.
//
// Synthesize waits FakeOptions.Delay (returning ctx.Err() if the context
// ends first), then returns FakeOptions.Err if set, a *BadRequestError with
// code input_too_long when the text exceeds MaxChars (default 1000), and
// otherwise a silent 24 kHz 16-bit mono WAV lasting 60 ms per character

package tts

import (
	"context"
	"encoding/binary"
	"fmt"
	"time"
	"unicode/utf8"
)

const (
	fakeSampleRate     = 24000
	fakeSamplesPerChar = fakeSampleRate * 60 / 1000
)

type FakeOptions struct {
	Delay    time.Duration
	Err      error
	MaxChars int
}

type Fake struct {
	opts FakeOptions
}

func NewFake(opts FakeOptions) *Fake {
	if opts.MaxChars == 0 {
		opts.MaxChars = 1000
	}
	return &Fake{opts: opts}
}

func (f *Fake) Info() Info {
	return Info{Name: "fake", Model: "fake", Format: "wav", MaxCharsPerRequest: f.opts.MaxChars, SampleRate: fakeSampleRate}
}

func (f *Fake) Voices(ctx context.Context) ([]Voice, error) {
	return []Voice{{Name: "fake", Fingerprint: "fake"}}, nil
}

func (f *Fake) Health(ctx context.Context) (Health, error) {
	return Health{Status: "ready", Engine: "fake"}, nil
}

func (f *Fake) Synthesize(ctx context.Context, req SynthesizeRequest) (SynthesizeResult, error) {
	t := time.NewTimer(f.opts.Delay)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return SynthesizeResult{}, ctx.Err()
	case <-t.C:
	}
	if f.opts.Err != nil {
		return SynthesizeResult{}, f.opts.Err
	}
	n := utf8.RuneCountInString(req.Text)
	if n > f.opts.MaxChars {
		return SynthesizeResult{}, &BadRequestError{
			Param:   "input",
			Code:    CodeInputTooLong,
			Message: fmt.Sprintf("input is %d characters; the limit is %d", n, f.opts.MaxChars),
		}
	}
	return SynthesizeResult{Audio: silentWAV(n * fakeSamplesPerChar), Format: "wav"}, nil
}

func silentWAV(samples int) []byte {
	dataLen := samples * 2
	b := make([]byte, 44+dataLen)
	copy(b[0:], "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+dataLen))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], fakeSampleRate)
	binary.LittleEndian.PutUint32(b[28:], fakeSampleRate*2)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(dataLen))
	return b
}
