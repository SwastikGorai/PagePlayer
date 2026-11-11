package audio

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/tts"
)

func TestNormalizeDetailsHashIdentically(t *testing.T) {
	a := "Dr. Smith said \u201chello\u201d to the\u00a0crowd.[3]\r\n\r\nUpdated 5 mins ago\r\n\r\nIt\u2019s   a second\u200b paragraph\nwrapped on two lines."
	b := "Dr. Smith said \"hello\" to the crowd.\n\n\n3 hours ago\n\nIt's a second paragraph wrapped on two lines.\n"
	pa, pb := Normalize(a), Normalize(b)
	if len(pa) != 2 || ContentHash(pa) != ContentHash(pb) {
		t.Fatalf("normalized forms differ:\n%q\n%q", pa, pb)
	}
	if ContentHash(pa) == ContentHash(Normalize(b+"\n\nA third.")) {
		t.Fatal("a real change must change the hash")
	}
}

func TestChunksGolden(t *testing.T) {
	cases := []struct {
		name  string
		paras []string
		max   int
		want  []string
	}{
		{"short paragraphs stay separate", []string{"Hi.", "Yo."}, 300, []string{"Hi.", "Yo."}},
		{"first sentence is its own chunk", []string{"First one. Second one. Third one."}, 300,
			[]string{"First one.", "Second one. Third one."}},
		{"abbreviations do not end sentences", []string{"Intro.", "Dr. Who met Mr. J. K. Fox in the U.S. capital at 5 p.m. sharp. Then they left."}, 300,
			[]string{"Intro.", "Dr. Who met Mr. J. K. Fox in the U.S. capital at 5 p.m. sharp. Then they left."}},
		{"abbreviations survive a tight limit", []string{"Intro.", "Dr. Who met Mr. Fox today. Then they left for good."}, 30,
			[]string{"Intro.", "Dr. Who met Mr. Fox today.", "Then they left for good."}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Chunks(c.paras, c.max)
			if strings.Join(got, "|") != strings.Join(c.want, "|") {
				t.Fatalf("got %q\nwant %q", got, c.want)
			}
		})
	}

	long := strings.TrimSpace(strings.Repeat("This sentence is exactly forty chars long. ", 12))
	got := Chunks([]string{"Intro.", long, strings.Repeat("x", 250)}, 100)
	for _, c := range got {
		if utf8.RuneCountInString(c) > 100 {
			t.Fatalf("chunk over the limit: %q", c)
		}
	}
	if len(got) != 10 || strings.Join(got[1:7], " ") != long {
		t.Fatalf("long paragraph not split on sentence ends (%d chunks): %q", len(got), got)
	}

	head := Chunks([]string{strings.Repeat("word ", 80) + "end."}, 1000)[0]
	if n := utf8.RuneCountInString(head); n > 200 || n < 100 {
		t.Fatalf("first chunk is %d chars, want a cut near 200", n)
	}
}

func TestEditingOneParagraphChangesOnlyItsChunks(t *testing.T) {
	paras := []string{
		"The opening line. It has a second sentence. And a third one here.",
		strings.TrimSpace(strings.Repeat("Middle paragraph sentence number one. ", 8)),
		"Short.",
		strings.TrimSpace(strings.Repeat("Closing thoughts go on for a while. ", 6)),
	}
	perParagraph := func(ps []string) [][]string {
		out := make([][]string, len(ps))
		chunks := Chunks(ps, 120)
		joined := 0
		for i, p := range ps {
			want := strings.Join(strings.Fields(p), " ")
			acc := ""
			for acc != want {
				acc = strings.TrimSpace(acc + " " + chunks[joined])
				out[i] = append(out[i], Hash(chunks[joined]))
				joined++
			}
		}
		return out
	}
	base := perParagraph(paras)
	for n := range paras {
		edited := append([]string{}, paras...)
		edited[n] = strings.Replace(edited[n], ".", " indeed.", 1) + " Added."
		got := perParagraph(edited)
		for i := range paras {
			same := strings.Join(got[i], ",") == strings.Join(base[i], ",")
			if i != n && !same {
				t.Fatalf("editing paragraph %d changed the chunks of paragraph %d", n, i)
			}
			if i == n && same {
				t.Fatalf("editing paragraph %d did not change its chunks", n)
			}
		}
	}
	if first := Chunks(paras, 120)[0]; first != "The opening line." {
		t.Fatalf("first chunk moved: %q", first)
	}
}

func TestVoiceProfileAndKeys(t *testing.T) {
	p := VoiceProfile{Provider: "kokoro", Model: "kokoro-82m", Voice: "af_heart", Fingerprint: "abc"}.String()
	if p != "kokoro:kokoro-82m:af_heart:1:abc:norm_v1" {
		t.Fatal(p)
	}
	for _, k := range []string{SegmentKey("cli", p, Hash("x")), RevisionKey("cli", "id")} {
		if err := store.ValidKey(k); err != nil {
			t.Fatal(err)
		}
	}
}

type countingTTS struct {
	tts.TTSProvider
	calls int
}

func (c *countingTTS) Synthesize(ctx context.Context, req tts.SynthesizeRequest) (tts.SynthesizeResult, error) {
	c.calls++
	return c.TTSProvider.Synthesize(ctx, req)
}

func TestSynthRerunMakesNoTTSCalls(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	ctx := context.Background()
	speaker := &countingTTS{TTSProvider: tts.NewFake(tts.FakeOptions{})}
	s := &Synth{TTS: speaker, Blobs: store.NewMem(), Profile: "p", Scope: "cli"}
	chunks := Chunks(Normalize("One sentence here. Another sentence follows.\n\nSecond paragraph."), 100)

	run := func() int64 {
		var segs []Segment
		for i, c := range chunks {
			seg, _, err := s.Segment(ctx, i, c)
			if err != nil {
				t.Fatal(err)
			}
			segs = append(segs, seg)
		}
		n, err := s.Stitch(ctx, segs, RevisionKey("cli", "out"))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	size := run()
	if speaker.calls != len(chunks) {
		t.Fatalf("calls = %d, want %d", speaker.calls, len(chunks))
	}
	if run() != size || speaker.calls != len(chunks) {
		t.Fatalf("rerun made TTS calls or changed the output (calls %d)", speaker.calls)
	}

	want := 0
	for _, c := range chunks {
		want += utf8.RuneCountInString(c)*60 + GapMS
	}
	want -= GapMS
	if got := DurationMS(size); got < want || got > want+len(chunks)*100 {
		t.Fatalf("duration from size = %d ms, want about %d ms", got, want)
	}
	if DurationMS(int64(len(silence))) != GapMS {
		t.Fatalf("the gap is %d ms, want %d", DurationMS(int64(len(silence))), GapMS)
	}
	out, _ := store.ReadAll(ctx, s.Blobs, RevisionKey("cli", "out"))
	probe := exec.Command("ffmpeg", "-v", "warning", "-xerror", "-i", "pipe:0", "-f", "null", "-")
	probe.Stdin = bytes.NewReader(out)
	if msg, err := probe.CombinedOutput(); err != nil || len(msg) > 0 {
		t.Fatalf("the stitched file does not decode cleanly: %v %s", err, msg)
	}
}
