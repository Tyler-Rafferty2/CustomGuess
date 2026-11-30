package services

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestParseVerdict(t *testing.T) {
	cases := map[string]string{
		"yes": "yes", " YES ": "yes", "Yes.": "yes", "no": "no",
		"unclear": "unclear", "invalid": "invalid", "maybe": "", "": "",
	}
	for in, want := range cases {
		if got := ParseVerdict(in); got != want {
			t.Errorf("ParseVerdict(%q) = %q, want %q", in, got, want)
		}
	}
}

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 128, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func decodedSize(t *testing.T, data []byte) (int, int) {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("output is not a JPEG: %v", err)
	}
	return img.Bounds().Dx(), img.Bounds().Dy()
}

func TestDownscaleImage_Shrinks(t *testing.T) {
	out, err := DownscaleImage(pngBytes(t, 2000, 1000), 512)
	if err != nil {
		t.Fatal(err)
	}
	if w, h := decodedSize(t, out); w != 512 || h != 256 {
		t.Errorf("got %dx%d, want 512x256", w, h)
	}
}

func TestDownscaleImage_NoUpscale(t *testing.T) {
	out, err := DownscaleImage(pngBytes(t, 300, 200), 512)
	if err != nil {
		t.Fatal(err)
	}
	if w, h := decodedSize(t, out); w != 300 || h != 200 {
		t.Errorf("got %dx%d, want 300x200", w, h)
	}
}

func TestDownscaleImage_Garbage(t *testing.T) {
	if _, err := DownscaleImage([]byte("definitely not an image, just random bytes"), 512); err == nil {
		t.Error("expected error for garbage input")
	}
}
