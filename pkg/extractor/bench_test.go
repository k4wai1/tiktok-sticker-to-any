package extractor

import (
	"image"
	"image/color"
	"testing"
)

func BenchmarkDetectImage(b *testing.B) {
	f := syntheticScreenshot(true)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := DetectImage(f); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkFloodFill(b *testing.B) {
	src := image.NewRGBA(image.Rect(0, 0, 346, 330))
	for i := 0; i < len(src.Pix); i += 4 {
		src.Pix[i], src.Pix[i+1], src.Pix[i+2], src.Pix[i+3] = 0x1E, 0x1E, 0x1E, 255
	}
	for y := 40; y < 290; y++ {
		for x := 30; x < 316; x++ {
			src.SetRGBA(x, y, color.RGBA{0x33, 0xAA, 0x77, 255})
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		img := image.NewRGBA(src.Bounds())
		copy(img.Pix, src.Pix)
		RemoveBackground(img, Color{0x1E, 0x1E, 0x1E}, 5)
	}
}

func BenchmarkDetectLoop(b *testing.B) {
	data := syntheticLoop(150, 30)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		DetectLoop(data, 150, 15, 0.25)
	}
}
