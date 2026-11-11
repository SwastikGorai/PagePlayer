package audio

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

const (
	NormVersion     = "norm_v1"
	firstChunkLimit = 200
)

var (
	paragraphBreak = regexp.MustCompile(`\n[ \t]*\n\s*`)
	citation       = regexp.MustCompile(`\[\d{1,3}\]`)
	relativeDate   = regexp.MustCompile(`(?i)^((last )?(updated|posted|published|edited|modified))?[:\s]*(about |over |almost )?(\d+|an?|a few)\s+(sec(ond)?|min(ute)?|hour|hr|day|week|month|year)s?\s+ago\.?$`)
	replacer       = strings.NewReplacer(
		"\u200b", "", "\u200c", "", "\u200d", "", "\ufeff", "", "\u00ad", "", "\u2060", "",
		"\u2018", "'", "\u2019", "'", "\u201a", "'", "\u201b", "'",
		"\u201c", `"`, "\u201d", `"`, "\u201e", `"`, "\u201f", `"`,
		"\u00a0", " ", "\u2026", "...",
	)
	abbreviations = map[string]bool{
		"dr": true, "mr": true, "mrs": true, "ms": true, "prof": true, "sr": true, "jr": true,
		"st": true, "vs": true, "etc": true, "no": true, "inc": true, "ltd": true, "co": true,
		"fig": true, "gen": true, "col": true, "lt": true, "mt": true, "sen": true, "rep": true,
		"gov": true, "approx": true, "dept": true, "est": true,
	}
)

func Normalize(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var out []string
	for _, para := range paragraphBreak.Split(text, -1) {
		var lines []string
		for _, line := range strings.Split(para, "\n") {
			line = citation.ReplaceAllString(replacer.Replace(line), "")
			line = strings.Join(strings.Fields(line), " ")
			if line == "" || relativeDate.MatchString(line) {
				continue
			}
			lines = append(lines, line)
		}
		if len(lines) > 0 {
			out = append(out, strings.Join(lines, " "))
		}
	}
	return out
}

func ContentHash(paragraphs []string) string {
	return Hash(strings.Join(paragraphs, "\n\n"))
}

func Hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func Chunks(paragraphs []string, maxChars int) []string {
	if maxChars <= 0 {
		return nil
	}
	var out []string
	for i, para := range paragraphs {
		sentences := splitSentences(para)
		if len(sentences) == 0 {
			continue
		}
		if i == 0 {
			head, rest := firstChunk(sentences, min(firstChunkLimit, maxChars))
			out = append(out, head)
			sentences = rest
		}
		out = append(out, pack(sentences, maxChars)...)
	}
	return out
}

func firstChunk(sentences []string, limit int) (string, []string) {
	head := []rune(sentences[0])
	if len(head) <= limit {
		return sentences[0], sentences[1:]
	}
	cut := cutPoint(head, limit)
	rest := strings.TrimSpace(string(head[cut:]))
	return strings.TrimSpace(string(head[:cut])), append([]string{rest}, sentences[1:]...)
}

func pack(sentences []string, maxChars int) []string {
	var out []string
	cur := ""
	flush := func() {
		if cur != "" {
			out = append(out, cur)
			cur = ""
		}
	}
	for _, s := range sentences {
		runes := []rune(s)
		for len(runes) > maxChars {
			flush()
			cut := cutPoint(runes, maxChars)
			out = append(out, strings.TrimSpace(string(runes[:cut])))
			runes = []rune(strings.TrimSpace(string(runes[cut:])))
		}
		s = string(runes)
		if s == "" {
			continue
		}
		if cur != "" && len([]rune(cur))+1+len(runes) > maxChars {
			flush()
		}
		if cur == "" {
			cur = s
		} else {
			cur += " " + s
		}
	}
	flush()
	return out
}

func cutPoint(runes []rune, limit int) int {
	for i := limit; i > limit/2; i-- {
		if unicode.IsSpace(runes[i-1]) {
			return i
		}
	}
	return limit
}

func splitSentences(para string) []string {
	runes := []rune(para)
	var out []string
	start := 0
	for i, r := range runes {
		if r != '.' && r != '!' && r != '?' {
			continue
		}
		end := i + 1
		for end < len(runes) && strings.ContainsRune(`"')]`, runes[end]) {
			end++
		}
		if end >= len(runes) || !unicode.IsSpace(runes[end]) {
			continue
		}
		if r == '.' && isAbbreviation(runes[start:i]) {
			continue
		}
		out = append(out, strings.TrimSpace(string(runes[start:end])))
		start = end
	}
	if tail := strings.TrimSpace(string(runes[start:])); tail != "" {
		out = append(out, tail)
	}
	return out
}

func isAbbreviation(before []rune) bool {
	i := len(before)
	for i > 0 && !unicode.IsSpace(before[i-1]) {
		i--
	}
	word := strings.ToLower(strings.TrimLeft(string(before[i:]), `"'([`))
	if word == "" {
		return false
	}
	if strings.Contains(word, ".") || abbreviations[word] {
		return true
	}
	r := []rune(word)
	return len(r) == 1 && unicode.IsLetter(r[0])
}

type VoiceProfile struct {
	Provider    string
	Model       string
	Voice       string
	Speed       float64
	Fingerprint string
}

func (v VoiceProfile) String() string {
	speed := v.Speed
	if speed == 0 {
		speed = 1
	}
	return strings.Join([]string{
		v.Provider, v.Model, v.Voice, strconv.FormatFloat(speed, 'g', -1, 64), v.Fingerprint, NormVersion,
	}, ":")
}

func ProfileID(profile string) string {
	return Hash(profile)[:16]
}

func SegmentKey(scope, profile, chunkHash string) string {
	return "seg/" + scope + "/" + ProfileID(profile) + "/" + chunkHash + ".mp3"
}

func RevisionKey(scope, revisionID string) string {
	return "rev/" + scope + "/" + revisionID + ".mp3"
}
