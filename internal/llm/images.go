package llm

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
)

const (
	// MaxImageBytes — максимальный размер одного изображения (decoded).
	MaxImageBytes = 5 << 20
	// MaxImagesPerMessage — максимальное число изображений в одном сообщении.
	MaxImagesPerMessage = 4
)

// Image — изображение в сообщении: media_type (image/png|jpeg|gif|webp) и base64 Data без префикса data:.
type Image struct {
	MediaType string `json:"media_type"`
	Data      string `json:"data,omitempty"`
}

// supportedImageMediaTypes — допустимые media_type изображений.
var supportedImageMediaTypes = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/gif":  true,
	"image/webp": true,
}

// DetectImageMediaType определяет media_type по содержимому; "" если это не png/jpeg/gif/webp.
func DetectImageMediaType(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	sniffed := http.DetectContentType(data)
	if supportedImageMediaTypes[sniffed] {
		return sniffed
	}
	// Магические сигнатуры (на случай, если sniff не распознал или тип нестандартный).
	switch {
	case len(data) >= 8 && bytes.Equal(data[:8], []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "image/jpeg"
	case len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a"))):
		return "image/gif"
	case len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return "image/webp"
	}
	return ""
}

// ImageFromBytes проверяет и кодирует изображение в base64 Image.
func ImageFromBytes(data []byte) (Image, error) {
	if len(data) == 0 {
		return Image{}, errors.New("LLM: пустое изображение")
	}
	if len(data) > MaxImageBytes {
		return Image{}, fmt.Errorf("LLM: изображение больше %d байт", MaxImageBytes)
	}
	mediaType := DetectImageMediaType(data)
	if mediaType == "" {
		return Image{}, errors.New("LLM: неподдерживаемый тип изображения (ожидается png, jpeg, gif или webp)")
	}
	return Image{MediaType: mediaType, Data: base64.StdEncoding.EncodeToString(data)}, nil
}

// ImageFromFile читает файл (не больше MaxImageBytes) и возвращает Image.
func ImageFromFile(path string) (Image, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Image{}, fmt.Errorf("LLM: не удалось прочитать изображение %s: %w", path, err)
	}
	if info.Size() > MaxImageBytes {
		return Image{}, fmt.Errorf("LLM: изображение %s больше %d байт", path, MaxImageBytes)
	}
	f, err := os.Open(path)
	if err != nil {
		return Image{}, fmt.Errorf("LLM: не удалось прочитать изображение %s: %w", path, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxImageBytes+1))
	if err != nil {
		return Image{}, fmt.Errorf("LLM: не удалось прочитать изображение %s: %w", path, err)
	}
	if len(data) > MaxImageBytes {
		return Image{}, fmt.Errorf("LLM: изображение %s больше %d байт", path, MaxImageBytes)
	}
	return ImageFromBytes(data)
}

// ValidateImages проверяет список изображений: количество, media_type, base64 и размер.
func ValidateImages(images []Image) error {
	if len(images) > MaxImagesPerMessage {
		return fmt.Errorf("LLM: слишком много изображений (%d, максимум %d)", len(images), MaxImagesPerMessage)
	}
	for i, img := range images {
		if !supportedImageMediaTypes[img.MediaType] {
			return fmt.Errorf("LLM: изображение %d: неподдерживаемый media_type %q", i+1, img.MediaType)
		}
		if img.Data == "" {
			return fmt.Errorf("LLM: изображение %d: пустые данные", i+1)
		}
		decoded, err := base64.StdEncoding.DecodeString(img.Data)
		if err != nil {
			return fmt.Errorf("LLM: изображение %d: некорректный base64: %w", i+1, err)
		}
		if len(decoded) > MaxImageBytes {
			return fmt.Errorf("LLM: изображение %d больше %d байт", i+1, MaxImageBytes)
		}
		if detected := DetectImageMediaType(decoded); detected != img.MediaType {
			return fmt.Errorf("LLM: изображение %d: содержимое %q не соответствует media_type %q", i+1, detected, img.MediaType)
		}
	}
	return nil
}
