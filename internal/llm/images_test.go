package llm

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 1x1 прозрачный PNG (валидный файл).
const testPNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func testImageBytes(t *testing.T, format string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	var err error
	switch format {
	case "png":
		err = png.Encode(&buf, img)
	case "jpeg":
		err = jpeg.Encode(&buf, img, nil)
	case "gif":
		err = gif.Encode(&buf, img, nil)
	default:
		t.Fatalf("unknown format %s", format)
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// webp — минимальный RIFF/WEBP заголовок (достаточно для sniffing).
var testWEBPBytes = []byte("RIFF\x24\x00\x00\x00WEBPVP8 \x18\x00\x00\x00")

func TestDetectImageMediaType(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"png stdlib", testImageBytes(t, "png"), "image/png"},
		{"png constant", mustDecodeBase64(t, testPNGBase64), "image/png"},
		{"jpeg", testImageBytes(t, "jpeg"), "image/jpeg"},
		{"gif", testImageBytes(t, "gif"), "image/gif"},
		{"webp", testWEBPBytes, "image/webp"},
		{"empty", nil, ""},
		{"text", []byte("hello world, not an image"), ""},
		{"pdf", []byte("%PDF-1.4\n..."), ""},
	}
	for _, tc := range cases {
		if got := DetectImageMediaType(tc.data); got != tc.want {
			t.Errorf("%s: DetectImageMediaType = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func mustDecodeBase64(t *testing.T, s string) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatalf("base64: %v", err)
	}
	return data
}

func TestImageFromBytesAndValidate(t *testing.T) {
	raw := mustDecodeBase64(t, testPNGBase64)
	img, err := ImageFromBytes(raw)
	if err != nil {
		t.Fatalf("ImageFromBytes: %v", err)
	}
	if img.MediaType != "image/png" {
		t.Errorf("media type = %q", img.MediaType)
	}
	if strings.HasPrefix(img.Data, "data:") {
		t.Errorf("data must not contain data: prefix")
	}
	decoded := mustDecodeBase64(t, img.Data)
	if !bytes.Equal(decoded, raw) {
		t.Errorf("base64 roundtrip mismatch")
	}
	if err := ValidateImages([]Image{img}); err != nil {
		t.Errorf("ValidateImages: %v", err)
	}

	if _, err := ImageFromBytes(nil); err == nil {
		t.Error("empty bytes: expected error")
	}
	if _, err := ImageFromBytes([]byte("plain text")); err == nil {
		t.Error("unsupported: expected error")
	}
	tooBig := append(append([]byte(nil), raw...), make([]byte, MaxImageBytes)...)
	if len(tooBig) <= MaxImageBytes {
		t.Fatal("fixture too small")
	}
	if _, err := ImageFromBytes(tooBig); err == nil {
		t.Error("oversized: expected error")
	}
}

func TestImageFromFile(t *testing.T) {
	dir := t.TempDir()
	raw := mustDecodeBase64(t, testPNGBase64)
	okPath := filepath.Join(dir, "tiny.png")
	if err := os.WriteFile(okPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	img, err := ImageFromFile(okPath)
	if err != nil {
		t.Fatalf("ImageFromFile: %v", err)
	}
	if img.MediaType != "image/png" || !bytes.Equal(mustDecodeBase64(t, img.Data), raw) {
		t.Errorf("unexpected image: %q", img.MediaType)
	}

	_, err = ImageFromFile(filepath.Join(dir, "missing.png"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file error = %v, want os.ErrNotExist wrap", err)
	}

	curPath := filepath.Join(dir, "cur.png")
	if err := os.WriteFile(curPath, []byte("not an image"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ImageFromFile(curPath); err == nil {
		t.Error("non-image: expected error")
	}

	bigPath := filepath.Join(dir, "big.png")
	bigData := append(append([]byte(nil), raw...), make([]byte, MaxImageBytes)...)
	if err := os.WriteFile(bigPath, bigData, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ImageFromFile(bigPath); err == nil {
		t.Error("oversized file: expected error")
	}
}

func TestValidateImages(t *testing.T) {
	ok := Image{MediaType: "image/png", Data: testPNGBase64}
	if err := ValidateImages([]Image{ok, ok, ok, ok}); err != nil {
		t.Errorf("4 images should be ok: %v", err)
	}
	if err := ValidateImages(nil); err != nil {
		t.Errorf("empty list should be ok: %v", err)
	}
	if err := ValidateImages([]Image{ok, ok, ok, ok, ok}); err == nil {
		t.Error("5 images: expected error")
	}
	if err := ValidateImages([]Image{{MediaType: "image/png", Data: "!!!not-base64!!!"}}); err == nil {
		t.Error("bad base64: expected error")
	}
	if err := ValidateImages([]Image{{MediaType: "image/bmp", Data: testPNGBase64}}); err == nil {
		t.Error("bad media type: expected error")
	}
	if err := ValidateImages([]Image{{MediaType: "image/png", Data: ""}}); err == nil {
		t.Error("empty data: expected error")
	}
	bigData := base64.StdEncoding.EncodeToString(append(mustDecodeBase64(t, testPNGBase64), make([]byte, MaxImageBytes)...))
	if err := ValidateImages([]Image{{MediaType: "image/png", Data: bigData}}); err == nil {
		t.Error("oversized decoded data: expected error")
	}
	// Содержимое должно соответствовать объявленному media_type.
	zeros := base64.StdEncoding.EncodeToString(make([]byte, 32))
	if err := ValidateImages([]Image{{MediaType: "image/png", Data: zeros}}); err == nil {
		t.Error("zeros declared as image/png: expected error")
	}
	jpegData := base64.StdEncoding.EncodeToString(testImageBytes(t, "jpeg"))
	if err := ValidateImages([]Image{{MediaType: "image/png", Data: jpegData}}); err == nil {
		t.Error("jpeg declared as image/png: expected error")
	}
	// Валидная PNG-сигнатура с добивкой до максимума допустима.
	padded := make([]byte, MaxImageBytes)
	copy(padded, mustDecodeBase64(t, testPNGBase64))
	if err := ValidateImages([]Image{{MediaType: "image/png", Data: base64.StdEncoding.EncodeToString(padded)}}); err != nil {
		t.Errorf("valid PNG-signature-prefixed max payload: %v", err)
	}
}

func TestMessageImagesJSONRoundTrip(t *testing.T) {
	want := Image{MediaType: "image/png", Data: testPNGBase64}
	m := Message{Role: "user", Content: "look", Images: []Image{want}}

	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"images":[{"media_type":"image/png","data":"`+testPNGBase64+`"}]`) {
		t.Fatalf("marshal = %s", data)
	}
	var back Message
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.Role != "user" || back.Content != "look" || len(back.Images) != 1 || back.Images[0] != want {
		t.Fatalf("roundtrip = %+v", back)
	}

	plain, err := json.Marshal(Message{Role: "user", Content: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plain), "images") {
		t.Fatalf("no images must omit field: %s", plain)
	}

	emptyData, err := json.Marshal(Image{MediaType: "image/png"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(emptyData), `"data"`) {
		t.Fatalf("empty data must be omitted: %s", emptyData)
	}
}
