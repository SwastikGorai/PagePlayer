package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/audio"
	"github.com/SwastikGorai/PagePlayer/internal/config"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/tts"
)

func synthCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("synth", flag.ContinueOnError)
	fs.SetOutput(stderr)
	endpoint := fs.String("endpoint", "", "sidecar base URL; empty uses the first TTS_ENDPOINTS entry")
	voice := fs.String("voice", "", "voice name; empty uses the engine's first voice")
	speed := fs.Float64("speed", 1, "speech speed")
	out := fs.String("out", "", "also write the stitched MP3 to this file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: podcastd synth [flags] article.txt")
		fs.Usage()
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := synth(ctx, fs.Arg(0), *endpoint, *voice, *speed, *out, stdout); err != nil {
		fmt.Fprintln(stderr, "podcastd: synth:", err)
		return 1
	}
	return 0
}

func synth(ctx context.Context, path, endpoint, voice string, speed float64, out string, stdout io.Writer) error {
	text, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	blobs, err := store.NewS3(cfg)
	if err != nil {
		return err
	}
	if endpoint == "" {
		endpoint = cfg.TTSEndpoints[0].URL
	}
	client, err := tts.NewClient(ctx, endpoint, tts.ClientOptions{})
	if err != nil {
		return err
	}
	voices, err := client.Voices(ctx)
	if err != nil {
		return err
	}
	profile, err := audio.ProfileFor(client.Info(), voices, voice, speed)
	if err != nil {
		return err
	}

	paragraphs := audio.Normalize(string(text))
	chunks := audio.Chunks(paragraphs, client.Info().MaxCharsPerRequest)
	if len(chunks) == 0 {
		return fmt.Errorf("%s has no text", path)
	}
	s := &audio.Synth{TTS: client, Blobs: blobs, Voice: profile.Voice, Speed: speed, Profile: profile.String(), Scope: "cli"}
	start := time.Now()
	calls := 0
	segments := make([]audio.Segment, len(chunks))
	for i, chunk := range chunks {
		seg, cached, err := s.Segment(ctx, i, chunk)
		if err != nil {
			return fmt.Errorf("chunk %d: %w", i, err)
		}
		if !cached {
			calls++
		}
		if i == 0 {
			fmt.Fprintf(stdout, "first chunk stored in %.2fs (cached=%v)\n", time.Since(start).Seconds(), cached)
		}
		segments[i] = seg
	}
	key := audio.RevisionKey("cli", audio.ContentHash(paragraphs)[:32]+"-"+audio.ProfileID(profile.String()))
	size, err := s.Stitch(ctx, segments, key)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "profile:  %s\nchunks:   %d\ntts calls: %d\naudio:    %s (%d bytes, %.1fs)\nelapsed:  %.2fs\n",
		profile, len(chunks), calls, key, size, float64(audio.DurationMS(size))/1000, time.Since(start).Seconds())
	if out != "" {
		data, err := store.ReadAll(ctx, blobs, key)
		if err != nil {
			return err
		}
		return os.WriteFile(out, data, 0o644)
	}
	return nil
}
