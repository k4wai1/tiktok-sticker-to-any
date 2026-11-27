package extractor

import (
	"image"
	"image/color"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func syntheticScreenshot(dark bool) *Frame {
	bg := Color{0x1E, 0x1E, 0x1E}
	feed := Color{0x0F, 0x0F, 0x0F}
	icons := Color{0xF0, 0xF0, 0xF0}
	if !dark {
		bg, feed, icons = Color{0xFF, 0xFF, 0xFF}, Color{0x7F, 0x7F, 0x7F}, Color{0x10, 0x10, 0x10}
	}
	f := NewFrame(720, 1640)
	for y := 0; y < f.H; y++ {
		c := feed
		if y >= 890 {
			c = bg
		}
		for x := 0; x < f.W; x++ {
			f.Set(x, y, c)
		}
	}
	fill := func(x1, y1, x2, y2 int, c Color) {
		for y := y1; y < y2; y++ {
			for x := x1; x < x2; x++ {
				f.Set(x, y, c)
			}
		}
	}
	fill(115, 640, 335, 860, Color{0x33, 0x66, 0x99}) // distractor en comentarios
	fill(38, 918, 70, 950, icons)                     // bandera
	fill(650, 918, 682, 950, icons)                   // X
	fill(190, 1010, 530, 1330, Color{0x33, 0xAA, 0x77})
	fill(32, 1422, 350, 1508, Color{0x2C, 0x2C, 0x2C})
	fill(370, 1422, 690, 1508, Color{0xFE, 0x2C, 0x55})
	return f
}

func syntheticGrayScreenshot(dark bool) *Frame {
	bg := Color{0x1E, 0x1E, 0x1E}
	feed := Color{0x0F, 0x0F, 0x0F}
	icons := Color{0xF0, 0xF0, 0xF0}
	btn := Color{0x2C, 0x2C, 0x2C}
	if !dark {
		bg, feed, icons = Color{0xFF, 0xFF, 0xFF}, Color{0x7F, 0x7F, 0x7F}, Color{0x10, 0x10, 0x10}
		btn = Color{0xE8, 0xE8, 0xE8}
	}
	f := NewFrame(720, 1640)
	for y := 0; y < f.H; y++ {
		c := feed
		if y >= 890 {
			c = bg
		}
		for x := 0; x < f.W; x++ {
			f.Set(x, y, c)
		}
	}
	fill := func(x1, y1, x2, y2 int, c Color) {
		for y := y1; y < y2; y++ {
			for x := x1; x < x2; x++ {
				f.Set(x, y, c)
			}
		}
	}
	fill(115, 640, 335, 860, Color{0x33, 0x66, 0x99}) // distractor en comentarios
	fill(38, 918, 70, 950, icons)                     // bandera
	fill(650, 918, 682, 950, icons)                   // X
	fill(190, 1010, 530, 1330, Color{0x33, 0xAA, 0x77})
	fill(32, 1422, 350, 1508, btn)  // Compartir, gris
	fill(370, 1422, 690, 1508, btn) // Usar, gris (sin rojo)
	return f
}

func TestDetectImageGrayButtonsDark(t *testing.T) {
	f := syntheticGrayScreenshot(true)
	d, err := DetectImage(f)
	if err != nil {
		t.Fatal(err)
	}
	if d.Modal.PinkFound {
		t.Fatal("no debía depender de #FE2C55")
	}
	if d.Modal.IconBottom == 0 || d.Modal.ButtonY < 1410 || d.Modal.ButtonY > 1435 {
		t.Fatalf("anclas estructurales incorrectas: iconBottom=%d botón=%d", d.Modal.IconBottom, d.Modal.ButtonY)
	}
	assertStickerRect(t, d.Rect)
}

func TestDetectImageGrayButtonsLight(t *testing.T) {
	f := syntheticGrayScreenshot(false)
	d, err := DetectImage(f)
	if err != nil {
		t.Fatal(err)
	}
	if d.Modal.PinkFound {
		t.Fatal("no debía depender de #FE2C55")
	}
	if d.Modal.IconBottom == 0 || d.Modal.ButtonY < 1410 || d.Modal.ButtonY > 1435 {
		t.Fatalf("anclas estructurales incorrectas: iconBottom=%d botón=%d", d.Modal.IconBottom, d.Modal.ButtonY)
	}
	assertStickerRect(t, d.Rect)
}

func TestCommentsOnlyRejected(t *testing.T) {
	f := NewFrame(720, 1640)
	for y := 0; y < f.H; y++ {
		c := Color{0x08, 0x08, 0x08}
		if y >= 870 {
			c = Color{0x1E, 0x1E, 0x1E}
		}
		for x := 0; x < f.W; x++ {
			f.Set(x, y, c)
		}
	}
	// Comentarios con stickers pequeños arriba a la izquierda, sin modal.
	for y := 620; y < 820; y++ {
		for x := 120; x < 320; x++ {
			f.Set(x, y, Color{0x33, 0x66, 0x99})
		}
	}
	block := Color{0x2A, 0x2A, 0x2A}
	for y := 940; y < 1560; y++ {
		for x := 80; x < 640; x += 3 {
			f.Set(x, y, block)
		}
	}
	if _, err := DetectImage(f); err == nil {
		t.Fatal("una captura solo de comentarios fue aceptada")
	}
}

func TestDetectImageSyntheticDark(t *testing.T) {
	d, err := DetectImage(syntheticScreenshot(true))
	if err != nil {
		t.Fatal(err)
	}
	if !d.Modal.Dark || d.Modal.Bg != (Color{0x1E, 0x1E, 0x1E}) {
		t.Fatalf("modo/fondo incorrectos: %+v", d.Modal)
	}
	if d.Modal.Top < 880 || d.Modal.Top > 900 || d.Modal.ButtonY < 1410 || d.Modal.ButtonY > 1430 {
		t.Fatalf("anclas incorrectas: top=%d botón=%d", d.Modal.Top, d.Modal.ButtonY)
	}
	assertStickerRect(t, d.Rect)
}

func TestDetectImageSyntheticLight(t *testing.T) {
	d, err := DetectImage(syntheticScreenshot(false))
	if err != nil {
		t.Fatal(err)
	}
	if d.Modal.Dark || d.Modal.Bg != (Color{0xFF, 0xFF, 0xFF}) {
		t.Fatalf("modo/fondo incorrectos: %+v", d.Modal)
	}
	assertStickerRect(t, d.Rect)
}

func assertStickerRect(t *testing.T, r Rect) {
	t.Helper()
	if abs(r.X-190) > 6 || abs(r.Y-1010) > 6 || abs(r.W-340) > 8 || abs(r.H-320) > 8 {
		t.Fatalf("bbox incorrecto: %s (esperado ~[190,1010 340x320])", r)
	}
	if math.Abs(float64(r.X+r.W/2)-360) > 28 {
		t.Fatalf("sticker no centrado: %s", r)
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestNoModalRejected(t *testing.T) {
	f := NewFrame(720, 1640)
	for i := range f.Data {
		f.Data[i] = 0x10
	}
	if _, err := DetectImage(f); err == nil {
		t.Fatal("se aceptó una captura sin modal de previsualización")
	}
}

func TestFloodFillRemovesBorderOnly(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 100; x++ {
			img.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	for y := 20; y < 80; y++ {
		for x := 20; x < 80; x++ {
			img.SetRGBA(x, y, color.RGBA{200, 30, 40, 255})
		}
	}
	removed := RemoveBackground(img, Color{255, 255, 255}, 22)
	if removed < 0.60 || removed > 0.68 {
		t.Fatalf("fracción eliminada inesperada: %.3f", removed)
	}
	if img.RGBAAt(50, 50).A != 255 || img.RGBAAt(50, 50).R != 200 {
		t.Fatal("el interior del sticker fue dañado")
	}
	if img.RGBAAt(0, 0).A != 0 || img.RGBAAt(99, 99).A != 0 {
		t.Fatal("el borde no fue eliminado")
	}
	if DecideBG("auto", false, removed) != "both" {
		t.Fatal("en modo claro con fondo removido se esperaban ambas versiones")
	}
	if DecideBG("auto", true, removed) != "remove" {
		t.Fatal("en modo oscuro con silueta se esperaba quitar el fondo")
	}
}

func TestFloodFillKeepsOpaqueSticker(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 40, 90, 160, 255
	}
	removed := RemoveBackground(img, Color{255, 255, 255}, 22)
	if removed > 0.02 {
		t.Fatalf("sticker opaco degradado: %.3f", removed)
	}
	if DecideBG("auto", true, removed) != "keep" {
		t.Fatal("un rectángulo opaco debe conservarse")
	}
}

func TestFloodFillDoesNotLeakInteriorHoles(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 30, 30, 30, 255
	}
	for y := 10; y < 30; y++ {
		for x := 10; x < 30; x++ {
			img.SetRGBA(x, y, color.RGBA{200, 200, 200, 255})
		}
	}
	for y := 18; y < 22; y++ {
		for x := 18; x < 22; x++ {
			img.SetRGBA(x, y, color.RGBA{30, 30, 30, 255})
		}
	}
	RemoveBackground(img, Color{30, 30, 30}, 22)
	if img.RGBAAt(20, 20).A != 255 {
		t.Fatal("un agujero interior no conectado al borde fue eliminado")
	}
}

func syntheticLoop(n, period int) []byte {
	data := make([]byte, n*64*64)
	for t := 0; t < n; t++ {
		v := uint8(30 + 180*(1+math.Sin(2*math.Pi*float64(t%period)/float64(period)))/2)
		for i := 0; i < 64*64; i++ {
			data[t*64*64+i] = v
		}
	}
	return data
}

func TestLoopExactPeriod(t *testing.T) {
	data := syntheticLoop(90, 10)
	li := DetectLoop(data, 90, 15, 0.25)
	if !li.Found || li.Lag != 10 {
		t.Fatalf("periodo incorrecto: %+v", li)
	}
	if math.Abs(li.Length-10.0/15.0) > 1e-6 {
		t.Fatalf("duración de loop incorrecta: %f", li.Length)
	}
	if li.T0 < 0.25 || li.T0 > 0.25+1 {
		t.Fatalf("t0 incorrecto: %f", li.T0)
	}
}

func TestLoopAtHalfWindow(t *testing.T) {
	data := syntheticLoop(20, 10)
	li := DetectLoop(data, 20, 15, 0)
	if !li.Found || li.Lag != 10 {
		t.Fatalf("no se detectó el periodo en el borde N/2: %+v", li)
	}
}

func TestLoopStatic(t *testing.T) {
	data := make([]byte, 90*64*64)
	for i := range data {
		data[i] = 128
	}
	li := DetectLoop(data, 90, 15, 0.25)
	if li.Found || !li.Static {
		t.Fatalf("contenido estático mal clasificado: %+v", li)
	}
}

func TestLoopTooShort(t *testing.T) {
	li := DetectLoop(syntheticLoop(5, 4), 5, 15, 0)
	if li.Found {
		t.Fatalf("video demasiado corto marked como loop: %+v", li)
	}
}

func TestAnimSizeIsBoundedAndEven(t *testing.T) {
	for _, tc := range []struct{ w, h, max int }{
		{348, 330, 160}, {330, 348, 160}, {342, 192, 160}, {100, 80, 160},
	} {
		w, h := animSize(Rect{W: tc.w, H: tc.h}, tc.max)
		if w > tc.max || h > tc.max || w < 2 || h < 2 || w%2 != 0 || h%2 != 0 {
			t.Fatalf("animSize(%d,%d,%d) = %dx%d", tc.w, tc.h, tc.max, w, h)
		}
		if float64(w)/float64(h) < 0.9*float64(tc.w)/float64(tc.h) ||
			float64(w)/float64(h) > 1.1*float64(tc.w)/float64(tc.h) {
			t.Fatalf("relación de aspecto alterada: %dx%d -> %dx%d", tc.w, tc.h, w, h)
		}
	}
	if w, h := animSize(Rect{W: 346, H: 330}, 0); w != 346 || h != 330 {
		t.Fatalf("maxdim=0 debe conservar la resolución nativa: %dx%d", w, h)
	}
	if got := animArgs(Rect{X: 186, Y: 1000, W: 348, H: 330}, 12, 0); got != "crop=348:330:186:1000,fps=12" {
		t.Fatalf("maxdim=0 añadió un scale innecesario: %s", got)
	}
	if got := animArgs(Rect{X: 186, Y: 1000, W: 348, H: 330}, 12, 160); !strings.HasPrefix(got, "crop=348:330:186:1000,scale=160:") {
		t.Fatalf("cadena de filtro inesperada: %s", got)
	}
}

func TestStrictFloodFillKeepsDarkArtwork(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 60, 60))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 0x1E, 0x1E, 0x1E, 255
	}
	for y := 10; y < 50; y++ {
		for x := 10; x < 50; x++ {
			img.SetRGBA(x, y, color.RGBA{0x24, 0x24, 0x24, 255})
		}
	}
	removed := RemoveBackground(img, Color{0x1E, 0x1E, 0x1E}, 5)
	if removed < 0.45 || removed > 0.65 {
		t.Fatalf("borde no eliminado con tolerancia estricta: %.3f", removed)
	}
	if img.RGBAAt(30, 30).A != 255 || img.RGBAAt(30, 30).R != 0x24 {
		t.Fatal("el fondo oscuro propio del sticker fue absorbido")
	}
}

func TestStrictFloodFillKeepsDarkSteelGrey(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 60, 60))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 0x1E, 0x1E, 0x1E, 255
	}
	for y := 8; y < 52; y++ {
		for x := 8; x < 52; x++ {
			img.SetRGBA(x, y, color.RGBA{0x2A, 0x2E, 0x35, 255})
		}
	}
	removed := RemoveBackground(img, Color{0x1E, 0x1E, 0x1E}, 5)
	if removed <= 0 || removed >= 0.5 {
		t.Fatalf("borde del modal no eliminado: %.3f", removed)
	}
	if img.RGBAAt(30, 30).A != 255 || img.RGBAAt(30, 30).R != 0x2A {
		t.Fatal("el fondo #2A2E35 del sticker fue borrado")
	}
}

func TestPerimeterGateSkipsSolidSticker(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 0x1E, 0x1E, 0x1E, 255
	}
	if r := RemoveBackground(img, Color{255, 255, 255}, 8); r != 0 {
		t.Fatalf("rectángulo sólido degradado: %.3f", r)
	}
}

func TestModalStabilityRejectsSlideIn(t *testing.T) {
	a := Modal{Top: 100, ButtonY: 500, PinkFound: true}
	if !modalStable(a, Modal{Top: 101, ButtonY: 501, PinkFound: true}, 800) {
		t.Fatal("se rechazaron dos frames estables")
	}
	if !modalStable(a, Modal{Top: 100, ButtonY: 500}, 800) {
		t.Fatal("el botón gris Usar también debe permitir estabilidad")
	}
	if modalStable(a, Modal{Top: 140, ButtonY: 560, PinkFound: true}, 800) {
		t.Fatal("se aceptó el modal mientras se deslizaba")
	}
	if modalStable(a, Modal{Top: 100, ButtonY: 0}, 800) {
		t.Fatal("se aceptó un frame sin fila de botones")
	}
}

func TestDetectFrameRespectsHardBandAndPink(t *testing.T) {
	f := NewFrame(360, 800)
	for y := 0; y < f.H; y++ {
		for x := 0; x < f.W; x++ {
			f.Set(x, y, Color{0x1E, 0x1E, 0x1E})
		}
	}
	fill := func(x1, y1, x2, y2 int, c Color) {
		for y := y1; y < y2; y++ {
			for x := x1; x < x2; x++ {
				f.Set(x, y, c)
			}
		}
	}
	fill(94, 420, 265, 600, Color{0x33, 0xAA, 0x77})
	fill(250, 660, 330, 680, Color{0xFE, 0x2C, 0x55})
	m := Modal{Top: 300, ButtonY: 700, Bg: Color{0x1E, 0x1E, 0x1E}, Dark: true, PinkFound: true, W: 360, H: 800}
	acc := NewAccumulator(360, 800)
	acc.Modal = m
	r, err := DetectFrame(f, acc, f)
	if err != nil {
		t.Fatal(err)
	}
	if r.Y+r.H > 684 {
		t.Fatalf("el recorte alcanzó la fila de botones: %s", r)
	}
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			if isTikTokPink(f.At(x, y)) {
				t.Fatalf("pink dentro del recorte: %s", r)
			}
		}
	}
	if absInt(r.X+r.W/2-180) > int(float64(f.W)*0.08) {
		t.Fatalf("sticker no centrado: %s", r)
	}
}

func TestIntegrationImages(t *testing.T) {
	dir := filepath.Join("..", "..", "ejemplos")
	files, err := filepath.Glob(filepath.Join(dir, "*.jpg"))
	if err != nil || len(files) == 0 {
		t.Skipf("sin capturas de ejemplo: %v", err)
	}
	ok := 0
	for _, p := range files {
		fr, err := DecodeImage(p)
		if err != nil {
			t.Fatal(err)
		}
		d, err := DetectImage(fr)
		if err != nil {
			t.Logf("sin modal (esperado en capturas de comentarios): %s: %v", filepath.Base(p), err)
			continue
		}
		center := float64(d.Rect.X+d.Rect.W/2) / float64(fr.W)
		if math.Abs(center-0.5) > 0.10 {
			t.Errorf("%s: sticker no centrado (%.3f): %s", filepath.Base(p), center, d.Rect)
		}
		if !d.Rect.Valid() {
			t.Errorf("%s: rectángulo inválido", filepath.Base(p))
		}
		ok++
	}
	if ok < 10 {
		t.Fatalf("solo se detectaron %d/%d capturas con modal", ok, len(files))
	}
}

func TestIntegrationOneVideo(t *testing.T) {
	if testing.Short() {
		t.Skip("integración de video omitida con -short")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg no disponible")
	}
	in := filepath.Join("..", "..", "ejemplos", "Screen_Recording_20261126_115156.mp4")
	if _, err := os.Stat(in); err != nil {
		t.Skip("video de ejemplo no disponible")
	}
	out, err := os.MkdirTemp("", "ttsticker-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(out)
	o := Options{Input: in, Output: filepath.Join(out, "loop.mp4"),
		Format: "mp4", BG: "keep", NoLoop: false, Debug: true}
	res, err := Process(o)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(res.Outputs[0], ".mp4") {
		t.Fatalf("salida inesperada: %v", res.Outputs)
	}
	fi, err := os.Stat(res.Outputs[0])
	if err != nil || fi.Size() < 1000 {
		t.Fatalf("archivo de salida vacío: %v %v", fi, err)
	}
	t.Logf("video: bbox=%s t0=%.3f L=%.3f loop=%v salida=%s",
		res.Rect, res.T0, res.LoopLength, res.LoopFound, res.Outputs[0])
}
