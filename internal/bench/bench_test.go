package bench

import (
	"context"
	"encoding/binary"
	"io"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/SwastikGorai/PagePlayer/internal/tts"
)

func TestSplitChunksParagraphs(t *testing.T) {
	got := SplitChunks("Alpha one.\n\nBeta two.\n\n", 100)
	want := []string{"Alpha one.", "Beta two."}
	if !slices.Equal(got, want) {
		t.Fatalf("SplitChunks = %q, want %q", got, want)
	}
	crlf := SplitChunks("Alpha one.\r\n\r\nBeta two.\r\n\r\nGamma three.", 100)
	if !slices.Equal(crlf, []string{"Alpha one.", "Beta two.", "Gamma three."}) {
		t.Fatalf("CRLF SplitChunks = %q", crlf)
	}
}

func TestSplitChunksLongParagraphCutAtSentenceEnds(t *testing.T) {
	got := SplitChunks("One one. Two two. Three three.", 10)
	want := []string{"One one.", "Two two.", "Three thr", "ee."}
	if !slices.Equal(got, want) {
		t.Fatalf("SplitChunks = %q, want %q", got, want)
	}
	for i, chunk := range got {
		if utf8.RuneCountInString(chunk) > 10 {
			t.Fatalf("chunk %d is longer than maxChars: %q", i, chunk)
		}
	}
}

func TestSplitChunksHardCutWithoutSentenceEnd(t *testing.T) {
	got := SplitChunks("abcdefghijklm", 4)
	want := []string{"abcd", "efgh", "ijkl", "m"}
	if !slices.Equal(got, want) {
		t.Fatalf("SplitChunks = %q, want %q", got, want)
	}
}

func TestSplitChunksBoundariesAtMaxChars(t *testing.T) {
	if got := SplitChunks("hello world", 11); !slices.Equal(got, []string{"hello world"}) {
		t.Fatalf("SplitChunks = %q", got)
	}
	if got := SplitChunks("Go go. Stop.", 6); !slices.Equal(got, []string{"Go go.", "Stop."}) {
		t.Fatalf("SplitChunks = %q", got)
	}
	if got := SplitChunks("", 10); len(got) != 0 {
		t.Fatalf("SplitChunks of empty text = %q", got)
	}
}

func TestFirstSegment(t *testing.T) {
	got := FirstSegment("First one here. Second one there.\n\nThird paragraph.", 200)
	if got != "First one here." {
		t.Fatalf("FirstSegment = %q", got)
	}
	got = FirstSegment("Just a few words here.\n\nSecond paragraph.", 200)
	if got != "Just a few words here." {
		t.Fatalf("FirstSegment = %q", got)
	}
	crlf := FirstSegment("Opening line.\r\n\r\nMore.", 200)
	if crlf != "Opening line." {
		t.Fatalf("FirstSegment = %q", crlf)
	}
}

func TestFirstSegmentCappedLongSentence(t *testing.T) {
	sample := strings.Repeat("a", 300) + ". B. C."
	got := FirstSegment(sample, 10)
	if got != "aaaaaaaaaa" {
		t.Fatalf("FirstSegment = %q", got)
	}
	if utf8.RuneCountInString(got) > 10 {
		t.Fatalf("FirstSegment exceeds cap: %q", got)
	}
}

func TestWavSecondsAgainstFake(t *testing.T) {
	res, err := tts.NewFake(tts.FakeOptions{}).Synthesize(context.Background(), tts.SynthesizeRequest{Text: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	secs, err := wavSeconds(res.Audio)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(secs-0.3) > 1e-9 {
		t.Fatalf("wavSeconds = %v, want 0.3", secs)
	}
	if _, err := wavSeconds([]byte("definitely not a wav")); err == nil {
		t.Fatal("want an error for a non-WAV body")
	}
}

func TestWavSecondsFormula(t *testing.T) {
	var b []byte
	put := func(s string) { b = append(b, s...) }
	u16 := func(v uint16) { b = binary.LittleEndian.AppendUint16(b, v) }
	u32 := func(v uint32) { b = binary.LittleEndian.AppendUint32(b, v) }
	put("RIFF")
	u32(36 + 16000)
	put("WAVEfmt ")
	u32(16)
	u16(1)
	u16(2)
	u32(8000)
	u32(2 * 8000)
	u16(2)
	u16(8)
	put("data")
	u32(16000)
	b = append(b, make([]byte, 16000)...)

	secs, err := wavSeconds(b)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(secs-1.0) > 1e-9 {
		t.Fatalf("wavSeconds = %v, want 1.0", secs)
	}
}

func TestRunAgainstFake(t *testing.T) {
	sample := "Alpha beta. Gamma delta.\n\nEpsilon zeta."
	var progress strings.Builder
	rep, err := Run(context.Background(), tts.NewFake(tts.FakeOptions{MaxChars: 40}), sample, 2, 2, &progress)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Engine != "fake" || rep.Model != "fake" {
		t.Fatalf("engine/model = %q/%q", rep.Engine, rep.Model)
	}
	if len(rep.RTF) != 2 || len(rep.FirstSegment) != 2 || len(rep.PassWall) != 2 || len(rep.PassAudio) != 2 {
		t.Fatalf("per-repeat slices: %+v", rep)
	}
	if math.Abs(rep.PassAudio[0]-2.22) > 1e-9 || math.Abs(rep.PassAudio[1]-2.22) > 1e-9 {
		t.Fatalf("PassAudio = %v %v, want 2.22 for every pass", rep.PassAudio[0], rep.PassAudio[1])
	}
	if rep.MedianRTF < 0 || rep.MedianRTF >= maxRTF {
		t.Fatalf("MedianRTF = %v", rep.MedianRTF)
	}
	if rep.MedianWall < 0 || rep.ArticlesPerHourPerSlot < 0 || rep.MedianFirstSegment < 0 {
		t.Fatalf("medians: %v %v %v", rep.MedianWall, rep.ArticlesPerHourPerSlot, rep.MedianFirstSegment)
	}
	if rep.Mode != "progressive" {
		t.Fatalf("Mode = %q, want progressive", rep.Mode)
	}
	if rep.PeakRSSMB != nil || rep.MaxConcurrency != 0 || rep.QueueSize != 0 || rep.Threads != 0 {
		t.Fatalf("health fields: %+v", rep)
	}
	if rep.ArticlesPerHourPerCore != 0 {
		t.Fatalf("ArticlesPerHourPerCore = %v, want 0 with no reported concurrency", rep.ArticlesPerHourPerCore)
	}
	if rep.TwoRequestWall1 < 0 || rep.TwoRequestWall2 < 0 || rep.TwoRequestRate < 0 {
		t.Fatalf("two-request numbers: %v %v %v", rep.TwoRequestWall1, rep.TwoRequestWall2, rep.TwoRequestRate)
	}

	var table strings.Builder
	rep.WriteTable(&table)
	out := table.String()
	for _, want := range []string{"fake", "progressive", "n/a", "two concurrent requests", "concurrency raised to 2"} {
		if !strings.Contains(out, want) {
			t.Fatalf("WriteTable output %q misses %q", out, want)
		}
	}
}

func TestRunRejectsUnusableInputs(t *testing.T) {
	f := tts.NewFake(tts.FakeOptions{MaxChars: -1})
	if _, err := Run(context.Background(), f, "One.", 1, 1, io.Discard); err == nil {
		t.Fatal("want an error for a provider without a char limit")
	}
	if _, err := Run(context.Background(), tts.NewFake(tts.FakeOptions{}), "   \n\n  ", 1, 1, io.Discard); err == nil {
		t.Fatal("want an error for a sample without chunks")
	}
}

type overloadedFake struct {
	*tts.Fake
	calls atomic.Int32
}

func (f *overloadedFake) Synthesize(ctx context.Context, req tts.SynthesizeRequest) (tts.SynthesizeResult, error) {
	if f.calls.Add(1) == 4 {
		return tts.SynthesizeResult{}, tts.ErrOverloaded
	}
	return f.Fake.Synthesize(ctx, req)
}

func TestRunWarnsWhenTwoRequestRunFails(t *testing.T) {
	f := &overloadedFake{Fake: tts.NewFake(tts.FakeOptions{MaxChars: 40})}
	var out strings.Builder
	rep, err := Run(context.Background(), f, "Alpha beta. Gamma delta.", 1, 1, &out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "two-request run failed") {
		t.Fatalf("out %q does not warn about the two-request run", out.String())
	}
	if rep.TwoRequestWall1 != 0 || rep.TwoRequestWall2 != 0 || rep.TwoRequestRate != 0 {
		t.Fatalf("two-request numbers: %v %v %v, want zero", rep.TwoRequestWall1, rep.TwoRequestWall2, rep.TwoRequestRate)
	}
}

func TestReportFormulas(t *testing.T) {
	rep := &Report{
		RTF:            []float64{0.9, 0.5, 0.6},
		FirstSegment:   []float64{2, 2, 2},
		PassWall:       []float64{10, 30, 20},
		MaxConcurrency: 2,
	}
	rep.summarize(4)
	if rep.MedianRTF != 0.6 {
		t.Fatalf("MedianRTF = %v, want 0.6", rep.MedianRTF)
	}
	if rep.MedianFirstSegment != 2 {
		t.Fatalf("MedianFirstSegment = %v, want 2", rep.MedianFirstSegment)
	}
	if rep.MedianWall != 20 {
		t.Fatalf("MedianWall = %v, want 20", rep.MedianWall)
	}
	if rep.ArticlesPerHourPerSlot != 180 {
		t.Fatalf("ArticlesPerHourPerSlot = %v, want 180 (3600/20)", rep.ArticlesPerHourPerSlot)
	}
	if rep.ArticlesPerHourPerCore != 90 {
		t.Fatalf("ArticlesPerHourPerCore = %v, want 90 (180 * 2 / 4)", rep.ArticlesPerHourPerCore)
	}
	if got := median([]float64{10, 30}); got != 20 {
		t.Fatalf("median of two = %v, want 20", got)
	}
	if got := median([]float64{1, 3}); got != 2 {
		t.Fatalf("median of two = %v, want 2", got)
	}
}

func TestModeRecommendationBars(t *testing.T) {
	cases := []struct {
		name              string
		rtf, firstSegment float64
		want              string
	}{
		{"fast engine with quick first chunk", 0.6, 2, "progressive"},
		{"engine too slow for real time", 0.8, 2, "background"},
		{"first chunk over the latency budget", 0.6, 4, "background"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := &Report{RTF: []float64{tc.rtf}, FirstSegment: []float64{tc.firstSegment}, PassWall: []float64{10}}
			rep.summarize(1)
			if rep.Mode != tc.want {
				t.Fatalf("Mode = %q, want %q", rep.Mode, tc.want)
			}
		})
	}
}

func TestEmbeddedSample(t *testing.T) {
	words := strings.Fields(defaultSample)
	if len(words) < 1350 || len(words) > 1650 {
		t.Fatalf("embedded sample has %d words, want 1350-1650", len(words))
	}
	if !strings.Contains(defaultSample, "\n\n") {
		t.Fatal("embedded sample has no blank-line paragraph breaks")
	}
	for _, r := range defaultSample {
		if r > unicode.MaxASCII {
			t.Fatalf("non-ASCII rune %q in embedded sample", r)
		}
	}
	seg := FirstSegment(defaultSample, 200)
	if seg == "" || utf8.RuneCountInString(seg) > 200 {
		t.Fatalf("FirstSegment(sample, 200) = %q", seg)
	}
	if chunks := SplitChunks(defaultSample, 1000); len(chunks) == 0 {
		t.Fatal("SplitChunks produced no chunks for the embedded sample")
	}
}
