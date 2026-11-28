package service

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"testing"
)

func TestCompressArtwork(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1400, 1400))
	r := rand.New(rand.NewSource(1))
	for i := range img.Pix {
		img.Pix[i] = uint8(r.Intn(256))
	}
	img.Set(0, 0, color.RGBA{0, 0, 0, 0})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	out, format := compressArtwork(buf.Bytes(), "png")
	if format != "jpeg" || len(out) >= buf.Len() {
		t.Fatalf("got %s of %d bytes from %d", format, len(out), buf.Len())
	}
	if _, err := checkArtwork(out); err != nil {
		t.Fatal(err)
	}
	small := []byte("tiny")
	if got, f := compressArtwork(small, "png"); !bytes.Equal(got, small) || f != "png" {
		t.Fatal("small images must pass through unchanged")
	}
}
