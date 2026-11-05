package tts

import (
	"context"
	"fmt"
)

type TTSProvider interface {
	Info() Info
	Voices(ctx context.Context) ([]Voice, error)
	Synthesize(ctx context.Context, req SynthesizeRequest) (SynthesizeResult, error)
	Health(ctx context.Context) (Health, error)
}

type Info struct {
	Name               string
	Model              string
	Format             string
	MaxCharsPerRequest int
	SampleRate         int
}

type Health struct {
	Status     string
	Engine     string
	Error      string
	InFlight   int
	QueueDepth int
	Threads    int
}

type Voice struct {
	Name        string
	Fingerprint string
}

type SynthesizeRequest struct {
	Text  string
	Voice string
	Speed float64
}

type SynthesizeResult struct {
	Audio  []byte
	Format string
}

const (
	CodeNotReady      = "not_ready"
	CodeOverloaded    = "overloaded"
	CodeVoiceNotFound = "voice_not_found"
	CodeInputTooLong  = "input_too_long"
)

type BadRequestError struct {
	Param   string
	Code    string
	Message string
}

func (e *BadRequestError) Error() string {
	return fmt.Sprintf("tts: bad request (param=%s code=%s): %s", e.Param, e.Code, e.Message)
}
