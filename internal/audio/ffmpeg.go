package audio

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
)

const (
	SampleRate  = 24000
	BitrateKbps = 48
	GapMS       = 240
	ContentType = "audio/mpeg"
)

var encodeArgs = []string{
	"-ac", "1", "-ar", strconv.Itoa(SampleRate),
	"-c:a", "libmp3lame", "-b:a", strconv.Itoa(BitrateKbps) + "k",
	"-write_xing", "0", "-id3v2_version", "0", "-f", "mp3", "pipe:1",
}

func Transcode(ctx context.Context, wav []byte) ([]byte, error) {
	return ffmpeg(ctx, wav, "-i", "pipe:0")
}

var silence = func() []byte {
	frame := make([]byte, 144)
	copy(frame, []byte{0xFF, 0xF3, 0x64, 0xC4})
	return bytes.Repeat(frame, GapMS/24)
}()

func Stitch(segments [][]byte) []byte {
	return bytes.Join(segments, silence)
}

func DurationMS(size int64) int {
	return int(size * 8 / BitrateKbps)
}

func ffmpeg(ctx context.Context, stdin []byte, input ...string) ([]byte, error) {
	args := append([]string{"-hide_banner", "-loglevel", "error"}, input...)
	cmd := exec.CommandContext(ctx, "ffmpeg", append(args, encodeArgs...)...)
	cmd.Stdin = bytes.NewReader(stdin)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %s", err, bytes.TrimSpace(errOut.Bytes()))
	}
	if out.Len() == 0 {
		return nil, fmt.Errorf("ffmpeg: produced no audio")
	}
	return out.Bytes(), nil
}
