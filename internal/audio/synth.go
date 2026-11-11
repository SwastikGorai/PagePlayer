package audio

import (
	"context"
	"errors"
	"fmt"

	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/tts"
)

type Speaker interface {
	Synthesize(ctx context.Context, req tts.SynthesizeRequest) (tts.SynthesizeResult, error)
}

type Segment struct {
	Index int
	Hash  string
	Key   string
	Bytes int64
}

type Synth struct {
	TTS     Speaker
	Blobs   store.BlobStore
	Voice   string
	Speed   float64
	Profile string
	Scope   string
	Lookup  func(ctx context.Context, seg Segment) (Segment, bool, error)
	Record  func(ctx context.Context, seg Segment) error
}

func (s *Synth) Cached(ctx context.Context, index int, chunk string) (Segment, bool, error) {
	hash := Hash(chunk)
	seg := Segment{Index: index, Hash: hash, Key: SegmentKey(s.Scope, s.Profile, hash)}
	if s.Lookup != nil {
		return s.Lookup(ctx, seg)
	}
	info, err := s.Blobs.Head(ctx, seg.Key)
	if errors.Is(err, store.ErrNotFound) {
		return seg, false, nil
	}
	seg.Bytes = info.Size
	return seg, err == nil, err
}

func (s *Synth) Segment(ctx context.Context, index int, chunk string) (Segment, bool, error) {
	seg, ok, err := s.Cached(ctx, index, chunk)
	if err != nil || ok {
		return seg, ok, err
	}
	res, err := s.TTS.Synthesize(ctx, tts.SynthesizeRequest{Text: chunk, Voice: s.Voice, Speed: s.Speed})
	if err != nil {
		return seg, false, err
	}
	mp3, err := Transcode(ctx, res.Audio)
	if err != nil {
		return seg, false, err
	}
	if err := s.Blobs.Put(ctx, seg.Key, mp3, ContentType); err != nil {
		return seg, false, err
	}
	seg.Bytes = int64(len(mp3))
	if s.Record != nil {
		if err := s.Record(ctx, seg); err != nil {
			return seg, false, err
		}
	}
	return seg, false, nil
}

func (s *Synth) Stitch(ctx context.Context, segments []Segment, key string) (int64, error) {
	if len(segments) == 0 {
		return 0, fmt.Errorf("audio: nothing to stitch")
	}
	parts := make([][]byte, len(segments))
	for i, seg := range segments {
		b, err := store.ReadAll(ctx, s.Blobs, seg.Key)
		if err != nil {
			return 0, err
		}
		parts[i] = b
	}
	out, err := Stitch(ctx, parts)
	if err != nil {
		return 0, err
	}
	return int64(len(out)), s.Blobs.Put(ctx, key, out, ContentType)
}

func ProfileFor(info tts.Info, voices []tts.Voice, voice string, speed float64) (VoiceProfile, error) {
	for _, v := range voices {
		if voice == "" || v.Name == voice {
			return VoiceProfile{Provider: info.Name, Model: info.Model, Voice: v.Name, Speed: speed, Fingerprint: v.Fingerprint}, nil
		}
	}
	return VoiceProfile{}, fmt.Errorf("audio: voice %q is not served by %s", voice, info.Name)
}
