package bench

import (
	"context"
	_ "embed"
	"encoding/binary"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	"github.com/SwastikGorai/PagePlayer/internal/tts"
)

//go:embed testdata/sample-1500.txt
var defaultSample string

const (
	maxFirstSegmentSeconds = 3.0
	maxRTF                 = 0.7
)

type Report struct {
	Engine string
	Model  string

	RTF          []float64
	FirstSegment []float64
	PassWall     []float64
	PassAudio    []float64

	MedianRTF              float64
	MedianFirstSegment     float64
	MedianWall             float64
	ArticlesPerHourPerSlot float64
	ArticlesPerHourPerCore float64

	MaxConcurrency int
	QueueSize      int
	Threads        int
	PeakRSSMB      *float64

	TwoRequestWall1 float64
	TwoRequestWall2 float64
	TwoRequestRate  float64

	Mode string
}

func Run(ctx context.Context, p tts.TTSProvider, sample string, repeat, cores int, out io.Writer) (*Report, error) {
	if sample == "" {
		sample = defaultSample
	}
	info := p.Info()
	if info.MaxCharsPerRequest <= 0 {
		return nil, fmt.Errorf("bench: %s reports a max of %d chars per request", info.Name, info.MaxCharsPerRequest)
	}
	chunks := SplitChunks(sample, info.MaxCharsPerRequest)
	if len(chunks) == 0 {
		return nil, fmt.Errorf("bench: sample produced no chunks")
	}
	first := FirstSegment(sample, min(200, info.MaxCharsPerRequest))

	if _, err := p.Synthesize(ctx, tts.SynthesizeRequest{Text: first}); err != nil {
		return nil, fmt.Errorf("bench: warm-up synthesis failed: %w", err)
	}

	rep := &Report{Engine: info.Name, Model: info.Model}
	for i := 0; i < repeat; i++ {
		start := time.Now()
		if _, err := p.Synthesize(ctx, tts.SynthesizeRequest{Text: first}); err != nil {
			return nil, fmt.Errorf("bench: synthesizing the first segment: %w", err)
		}
		rep.FirstSegment = append(rep.FirstSegment, time.Since(start).Seconds())

		start = time.Now()
		var audio float64
		for j, chunk := range chunks {
			res, err := p.Synthesize(ctx, tts.SynthesizeRequest{Text: chunk})
			if err != nil {
				return nil, fmt.Errorf("bench: chunk %d: %w", j, err)
			}
			secs, err := wavSeconds(res.Audio)
			if err != nil {
				return nil, fmt.Errorf("bench: chunk %d: %w", j, err)
			}
			audio += secs
		}
		wall := time.Since(start).Seconds()
		if audio <= 0 {
			return nil, fmt.Errorf("bench: pass produced no audio")
		}
		rep.PassWall = append(rep.PassWall, wall)
		rep.PassAudio = append(rep.PassAudio, audio)
		rep.RTF = append(rep.RTF, wall/audio)
	}

	type attempt struct {
		wall  float64
		audio float64
		err   error
	}
	results := make(chan attempt, 2)
	for i := 0; i < 2; i++ {
		go func() {
			var a attempt
			start := time.Now()
			res, err := p.Synthesize(ctx, tts.SynthesizeRequest{Text: chunks[0]})
			a.wall = time.Since(start).Seconds()
			if err == nil {
				a.audio, err = wavSeconds(res.Audio)
			}
			a.err = err
			results <- a
		}()
	}
	a, b := <-results, <-results
	if a.err != nil || b.err != nil {
		err := a.err
		if err == nil {
			err = b.err
		}
		fmt.Fprintf(out, "warning: two-request run failed: %v\n", err)
		if ctx.Err() != nil {
			return nil, fmt.Errorf("bench: concurrent request: %w", err)
		}
	} else {
		rep.TwoRequestWall1 = a.wall
		rep.TwoRequestWall2 = b.wall
		if elapsed := max(a.wall, b.wall); elapsed > 0 {
			rep.TwoRequestRate = (a.audio + b.audio) / elapsed
		}
	}

	h, err := p.Health(ctx)
	if err != nil {
		fmt.Fprintf(out, "warning: health check failed, reporting zero limits and no peak RSS: %v\n", err)
	} else {
		rep.MaxConcurrency = h.MaxConcurrency
		rep.QueueSize = h.QueueSize
		rep.Threads = h.Threads
		if h.PeakRSSMB != nil {
			peak := *h.PeakRSSMB
			rep.PeakRSSMB = &peak
		}
	}
	rep.summarize(cores)
	return rep, nil
}

func (r *Report) summarize(cores int) {
	r.MedianRTF = median(r.RTF)
	r.MedianFirstSegment = median(r.FirstSegment)
	r.MedianWall = median(r.PassWall)
	if r.MedianWall > 0 {
		r.ArticlesPerHourPerSlot = 3600 / r.MedianWall
		r.ArticlesPerHourPerCore = r.ArticlesPerHourPerSlot * float64(r.MaxConcurrency) / float64(cores)
	}
	if r.MedianRTF < maxRTF && r.MedianFirstSegment <= maxFirstSegmentSeconds {
		r.Mode = "progressive"
	} else {
		r.Mode = "background"
	}
}

func (r *Report) WriteTable(w io.Writer) {
	peak := "n/a"
	if r.PeakRSSMB != nil {
		peak = fmt.Sprintf("%.0f", *r.PeakRSSMB)
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "engine\tmodel\trtf\tfirst_segment_s\twall_s\tpeak_rss_mb\tmax_concurrency\tqueue_size\tthreads\tarticles_per_hour_per_slot\tarticles_per_hour_per_core\trecommended mode")
	fmt.Fprintf(tw, "%s\t%s\t%.3f\t%.3f\t%.2f\t%s\t%d\t%d\t%d\t%.0f\t%.0f\t%s\n",
		r.Engine, r.Model, r.MedianRTF, r.MedianFirstSegment, r.MedianWall, peak,
		r.MaxConcurrency, r.QueueSize, r.Threads,
		r.ArticlesPerHourPerSlot, r.ArticlesPerHourPerCore, r.Mode)
	tw.Flush()
	fmt.Fprintf(w, "two concurrent requests: wall %.3f s and %.3f s, %.2f audio-seconds per wall-second (max_concurrency %d)\n",
		r.TwoRequestWall1, r.TwoRequestWall2, r.TwoRequestRate, r.MaxConcurrency)
	if r.MaxConcurrency < 2 {
		fmt.Fprintln(w, "note: the two-request run is only meaningful with the sidecar concurrency raised to 2")
	}
}

func SplitChunks(text string, maxChars int) []string {
	if maxChars <= 0 {
		return nil
	}
	var out []string
	for _, para := range paragraphs(text) {
		runes := []rune(para)
		if len(runes) <= maxChars {
			out = append(out, para)
			continue
		}
		out = append(out, cutParagraph(runes, maxChars)...)
	}
	return out
}

func FirstSegment(sample string, limit int) string {
	paras := paragraphs(sample)
	if len(paras) == 0 {
		return ""
	}
	runes := []rune(paras[0])
	end := len(runes)
	for i := 0; i < len(runes); i++ {
		if isSentenceEnd(runes, i) {
			end = i + 1
			break
		}
	}
	if end > limit {
		if cut := lastSentenceEnd(runes, 0, limit); cut > 0 {
			end = cut
		} else {
			end = limit
		}
	}
	return strings.TrimSpace(string(runes[:end]))
}

func paragraphs(text string) []string {
	blocks := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n\n")
	out := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if b = strings.TrimSpace(b); b != "" {
			out = append(out, b)
		}
	}
	return out
}

func cutParagraph(runes []rune, maxChars int) []string {
	var out []string
	for pos := 0; pos < len(runes); {
		if len(runes)-pos <= maxChars {
			out = appendChunk(out, runes[pos:])
			break
		}
		if cut := lastSentenceEnd(runes, pos, pos+maxChars); cut > pos {
			out = appendChunk(out, runes[pos:cut])
			pos = cut
			continue
		}
		out = appendChunk(out, runes[pos:pos+maxChars])
		pos += maxChars
	}
	return out
}

func appendChunk(out []string, runes []rune) []string {
	if s := strings.TrimSpace(string(runes)); s != "" {
		out = append(out, s)
	}
	return out
}

func lastSentenceEnd(runes []rune, lo, hi int) int {
	for i := hi - 1; i >= lo; i-- {
		if isSentenceEnd(runes, i) {
			return i + 1
		}
	}
	return 0
}

func isSentenceEnd(runes []rune, i int) bool {
	switch runes[i] {
	case '.', '!', '?':
	default:
		return false
	}
	return i+1 < len(runes) && unicode.IsSpace(runes[i+1])
}

func wavSeconds(body []byte) (float64, error) {
	if len(body) < 12 || string(body[:4]) != "RIFF" || string(body[8:12]) != "WAVE" {
		return 0, fmt.Errorf("bench: body is not a RIFF/WAVE file (%d bytes)", len(body))
	}
	var channels, rate, bits, dataBytes int
	for pos := 12; pos+8 <= len(body); {
		id := string(body[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(body[pos+4 : pos+8]))
		pos += 8
		if pos+size > len(body) {
			size = len(body) - pos
		}
		switch id {
		case "fmt ":
			if size >= 16 {
				channels = int(binary.LittleEndian.Uint16(body[pos+2 : pos+4]))
				rate = int(binary.LittleEndian.Uint32(body[pos+4 : pos+8]))
				bits = int(binary.LittleEndian.Uint16(body[pos+14 : pos+16]))
			}
		case "data":
			dataBytes = size
		}
		pos += size + size%2
	}
	if channels == 0 || bits < 8 || rate == 0 || dataBytes == 0 {
		return 0, fmt.Errorf("bench: WAV header is missing the fmt or data chunk")
	}
	return float64(dataBytes) / float64(channels*(bits/8)) / float64(rate), nil
}

func median(xs []float64) float64 {
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	n := len(s)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}
