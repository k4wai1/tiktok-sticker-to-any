package extractor

import (
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"os"
)

// Color is an 8-bit RGB color.
type Color struct {
	R, G, B uint8
}

func (c Color) Hex() string {
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

func (c Color) Luma() int {
	return (int(c.R)*299 + int(c.G)*587 + int(c.B)*114) / 1000
}

func dist2(a, b Color) int {
	dr := int(a.R) - int(b.R)
	dg := int(a.G) - int(b.G)
	db := int(a.B) - int(b.B)
	return dr*dr + dg*dg + db*db
}

// Rect is an image rectangle with a top-left origin.
type Rect struct {
	X, Y, W, H int
}

func (r Rect) String() string {
	return fmt.Sprintf("[%d,%d %dx%d]", r.X, r.Y, r.W, r.H)
}

func (r Rect) Valid() bool { return r.W > 0 && r.H > 0 }

// Frame is a single reusable RGB24 buffer. It is never copied per frame.
type Frame struct {
	W, H int
	Data []byte
}

func NewFrame(w, h int) *Frame {
	return &Frame{W: w, H: h, Data: make([]byte, w*h*3)}
}

func (f *Frame) At(x, y int) Color {
	i := (y*f.W + x) * 3
	return Color{f.Data[i], f.Data[i+1], f.Data[i+2]}
}

func (f *Frame) Set(x, y int, c Color) {
	i := (y*f.W + x) * 3
	f.Data[i], f.Data[i+1], f.Data[i+2] = c.R, c.G, c.B
}

// FillGray writes a single-channel luma plane into dst (reusing it).
func (f *Frame) FillGray(dst []byte) []byte {
	if cap(dst) < f.W*f.H {
		dst = make([]byte, f.W*f.H)
	}
	dst = dst[:f.W*f.H]
	for i, j := 0, 0; i < len(dst); i, j = i+1, j+3 {
		dst[i] = uint8((int(f.Data[j])*299 + int(f.Data[j+1])*587 + int(f.Data[j+2])*114) / 1000)
	}
	return dst
}

// Modal describes the preview bottom sheet found in a TikTok screenshot.
type Modal struct {
	Top        int
	IconBottom int
	ButtonY    int
	Bg         Color
	Dark       bool
	PinkFound  bool
	W, H       int
}

// ContentBand is the vertical strip where the previewed sticker can live:
// below the flag/X icon row and above the share/save buttons.
func (m Modal) ContentBand() (int, int) {
	top := m.Top + int(float64(m.H)*0.055)
	if m.IconBottom > 0 {
		top = m.IconBottom + max(2, int(float64(m.H)*0.01))
	}
	bottom := m.ButtonY - int(float64(m.H)*0.055)
	if bottom <= top {
		bottom = top + 1
	}
	return top, bottom
}

// Detection is the final sticker rectangle plus the modal metadata.
type Detection struct {
	Rect  Rect
	Modal Modal
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// DecodeImage loads a PNG or JPEG screenshot into one RGB24 frame.
func DecodeImage(path string) (*Frame, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	return ImageToFrame(img), nil
}

// ImageToFrame converts any Go image to a single RGB24 buffer.
func ImageToFrame(img image.Image) *Frame {
	b := img.Bounds()
	fr := NewFrame(b.Dx(), b.Dy())
	for y := 0; y < fr.H; y++ {
		for x := 0; x < fr.W; x++ {
			r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			fr.Set(x, y, Color{uint8(r >> 8), uint8(g >> 8), uint8(bl >> 8)})
		}
	}
	return fr
}

// FrameToImage wraps an RGB24 buffer as an image.RGBA.
func (f *Frame) FrameToImage() *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, f.W, f.H))
	for y := 0; y < f.H; y++ {
		for x := 0; x < f.W; x++ {
			c := f.At(x, y)
			out.SetRGBA(x, y, colorRGBA(c, 255))
		}
	}
	return out
}

func colorRGBA(c Color, a uint8) colorRGBAType {
	return colorRGBAType{R: c.R, G: c.G, B: c.B, A: a}
}

// colorRGBAType is image.RGBA's pixel type.
type colorRGBAType = color.RGBA

// findModal locates the bottom preview sheet using only margin colours, the
// pink Save button and geometric constraints. It works at any resolution.
func findModal(f *Frame) (Modal, error) {
	var m Modal
	m.W, m.H = f.W, f.H
	if f.W < 200 || f.H < 300 {
		return m, fmt.Errorf("resolución de captura demasiado pequeña: %dx%d", f.W, f.H)
	}

	mx1 := clamp(int(float64(f.W)*0.02), 0, f.W-1)
	mx2 := clamp(int(float64(f.W)*0.98), 0, f.W-1)
	startY := clamp(int(float64(f.H)*0.965), 0, f.H-1)
	minY := int(float64(f.H) * 0.30)
	bg := f.At(mx1, startY)

	// Walk upward along both margins while they keep the sheet colour.
	last := startY
	for y := startY; y >= minY; y-- {
		if dist2(f.At(mx1, y), bg) <= 10*10 && dist2(f.At(mx2, y), bg) <= 10*10 {
			last = y
		} else {
			break
		}
	}
	m.Top = last + 1
	if float64(startY-m.Top) < float64(f.H)*0.20 {
		return m, fmt.Errorf("no se encontró el modal de previsualización (panel inferior ausente)")
	}
	m.Bg = bg
	m.Dark = bg.Luma() < 100

	// Structural anchors, independent of button colour:
	//   1) flag + X row with an empty centre  -> yMin
	//   2) two symmetric pills with a centre gap -> yMax
	m.IconBottom = findIconRow(f, m)
	m.ButtonY = findButtonRow(f, m)
	if m.ButtonY <= 0 {
		// Optional hint only: a saturated #FE2C55 pill helps in ambiguous
		// layouts, but "Usar" (grey) sheets must work without it.
		m.ButtonY, m.PinkFound = findPinkButton(f, m)
	}
	if m.ButtonY <= 0 {
		m.ButtonY = findButtonBand(f, m)
	}

	if m.ButtonY <= m.Top+int(float64(f.H)*0.12) {
		return m, fmt.Errorf("no se encontraron los botones del modal")
	}
	return m, nil
}

// structuralTol is the per-channel contrast budget for UI anchors.
func structuralTol(dark bool) int {
	if dark {
		return 8
	}
	return 6
}

// findIconRow locates the flag (left) + X (right) row whose centre is empty.
// It returns the bottom y of that row, or 0 when no row is found.
func findIconRow(f *Frame, m Modal) int {
	tol := structuralTol(m.Dark)
	panelH := f.H - m.Top
	if panelH < 10 {
		return 0
	}
	y0 := m.Top + 1
	y1 := clamp(m.Top+int(float64(panelH)*0.15), y0+1, f.H-1)
	lx1, lx2 := int(float64(f.W)*0.03), int(float64(f.W)*0.15)
	rx1, rx2 := int(float64(f.W)*0.85), int(float64(f.W)*0.97)
	cx1, cx2 := int(float64(f.W)*0.20), int(float64(f.W)*0.80)
	minHits := max(3, int(float64(f.W)*0.01))
	maxCenter := max(2, int(float64(cx2-cx1)*0.02))

	rows := make([]bool, y1+1)
	for y := y0; y < y1; y++ {
		l, r, c := 0, 0, 0
		for x := lx1; x < lx2; x++ {
			if channelDist(f.At(x, y), m.Bg) > tol {
				l++
			}
		}
		for x := rx1; x < rx2; x++ {
			if channelDist(f.At(x, y), m.Bg) > tol {
				r++
			}
		}
		for x := cx1; x < cx2; x++ {
			if channelDist(f.At(x, y), m.Bg) > tol {
				c++
			}
		}
		rows[y] = l >= minHits && r >= minHits && c <= maxCenter
	}
	bestTop, bestLen, inRun, s := -1, 0, false, 0
	for y := y0; y <= y1; y++ {
		active := y < y1 && rows[y]
		if active {
			if !inRun {
				s, inRun = y, true
			}
		} else if inRun {
			if y-s > bestLen {
				bestLen, bestTop = y-s, s
			}
			inRun = false
		}
	}
	if bestTop < 0 {
		return 0
	}
	return bestTop + bestLen - 1
}

// findButtonRow scans downward from the icon row and returns the top of the
// first symmetric two-pill band: left [4%..48%], bg gap [48%..52%], right
// [52%..96%]. Both pills may be grey ("Compartir" + "Usar").
func findButtonRow(f *Frame, m Modal) int {
	tol := structuralTol(m.Dark)
	lx1, lx2 := int(float64(f.W)*0.04), int(float64(f.W)*0.48)
	gx1, gx2 := int(float64(f.W)*0.48), int(float64(f.W)*0.52)
	rx1, rx2 := int(float64(f.W)*0.52), int(float64(f.W)*0.96)
	lw, gw, rw := lx2-lx1, gx2-gx1, rx2-rx1
	if lw <= 0 || gw <= 0 || rw <= 0 {
		return -1
	}
	needL, needR := int(float64(lw)*0.75), int(float64(rw)*0.75)
	maxGap := int(float64(gw) * 0.35)
	y0 := m.Top + 1
	if m.IconBottom > 0 {
		y0 = m.IconBottom + 1
	}
	y1 := clamp(int(float64(f.H)*0.97), y0, f.H-1)
	minRun := max(3, int(float64(f.H)*0.025))

	inRun, s, last := false, -1, -1
	for y := y0; y <= y1; y++ {
		l, g, r := 0, 0, 0
		if y < y1 {
			for x := lx1; x < lx2; x++ {
				if channelDist(f.At(x, y), m.Bg) > tol {
					l++
				}
			}
			for x := gx1; x < gx2; x++ {
				if channelDist(f.At(x, y), m.Bg) > tol {
					g++
				}
			}
			for x := rx1; x < rx2; x++ {
				if channelDist(f.At(x, y), m.Bg) > tol {
					r++
				}
			}
		}
		active := y < y1 && l >= needL && r >= needR && g <= maxGap
		if active {
			if !inRun {
				s, inRun = y, true
			}
			last = y
		} else if inRun {
			if last-s+1 >= minRun {
				return s
			}
			inRun = false
		}
	}
	if inRun && last-s+1 >= minRun {
		return s
	}
	return -1
}

// findPinkButton is the optional #FE2C55 hint; it is never a requirement.
func findPinkButton(f *Frame, m Modal) (int, bool) {
	y0 := m.Top
	y1 := clamp(int(float64(f.H)*0.94), 0, f.H-1)
	x0 := int(float64(f.W) * 0.45)
	x1 := int(float64(f.W) * 0.98)
	pinkRows := make([]int, f.H)
	pinkMinX := make([]int, f.H)
	pinkMaxX := make([]int, f.H)
	for y := y0; y <= y1; y++ {
		pinkMinX[y], pinkMaxX[y] = f.W, 0
		for x := x0; x < x1; x++ {
			if isTikTokPink(f.At(x, y)) {
				pinkRows[y]++
				pinkMinX[y] = min(pinkMinX[y], x)
				pinkMaxX[y] = max(pinkMaxX[y], x)
			}
		}
	}
	pinkCut := int(float64(f.W) * 0.10)
	inPink := false
	var ps, pe int
	bestArea, buttonTop := 0, -1
	for y := y0; y <= y1+1; y++ {
		active := y <= y1 && pinkRows[y] >= pinkCut
		if active {
			if !inPink {
				ps, inPink = y, true
			}
			pe = y
		} else if inPink {
			area, loX, hiX := 0, f.W, 0
			for yy := ps; yy <= pe; yy++ {
				area += pinkRows[yy]
				loX = min(loX, pinkMinX[yy])
				hiX = max(hiX, pinkMaxX[yy])
			}
			if pe-ps >= f.H/50 &&
				float64(ps+pe)/2 > float64(m.Top)+float64(f.H)*0.22 &&
				float64(ps+pe)/2 < float64(f.H)*0.95 &&
				float64(loX+hiX)/2 > float64(f.W)*0.58 && area > bestArea {
				bestArea, buttonTop = area, ps
			}
			inPink = false
		}
	}
	return buttonTop, buttonTop > 0
}

func findButtonBand(f *Frame, m Modal) int {
	topLimit := m.Top + int(float64(f.H)*0.15)
	botLimit := clamp(int(float64(f.H)*0.94), 0, f.H-1)
	minRun := int(float64(f.H) * 0.025)
	bestTop := -1
	inRun := false
	var runTop, runBottom int
	for y := botLimit; y >= topLimit; y-- {
		hits := 0
		for i := 0; i < 32; i++ {
			x := int(float64(f.W) * (0.05 + 0.90*float64(i)/31))
			if dist2(f.At(x, y), m.Bg) > 8*8 {
				hits++
			}
		}
		if hits >= 24 {
			if !inRun {
				runTop, runBottom, inRun = y, y, true
			} else {
				runTop = y
			}
		} else if inRun {
			if runBottom-runTop >= minRun {
				bestTop = runTop
				break
			}
			inRun = false
		}
	}
	if bestTop < 0 {
		return -1
	}
	return bestTop
}

// modalStable rejects frames captured while the sheet is still sliding in or
// closing: the button row and the sheet edge must repeat within 2 px across
// two consecutive samples. Pink Save is preferred, but share sheets with a
// grey "Usar" button use the detected button band instead.
func modalStable(prev, cur Modal, h int) bool {
	if prev.ButtonY <= 0 || cur.ButtonY <= 0 {
		return false
	}
	if absInt(cur.ButtonY-prev.ButtonY) > 2 || absInt(cur.Top-prev.Top) > 2 {
		return false
	}
	return true
}

// isTikTokPink matches the Save/Seguir pill (#FE2C55) after H.264/JPEG noise.
func isTikTokPink(c Color) bool {
	return c.R > 195 && c.G < 115 && c.B > 50 && c.B < 175 &&
		int(c.R)-int(c.G) > 105 && int(c.R)-int(c.B) > 75
}

func contrastTolerance(dark bool, lowRes bool) int {
	tol := 12
	if !dark {
		tol = 5
	}
	if lowRes {
		tol += 3
	}
	return tol
}

// DetectImage detects the centred previewed sticker in a still screenshot.
func DetectImage(f *Frame) (Detection, error) {
	m, err := findModal(f)
	if err != nil {
		return Detection{}, err
	}
	bandTop, bandBottom := m.ContentBand()
	tol2sq := contrastTolerance(m.Dark, false)
	tol2 := tol2sq * tol2sq
	xlo := int(float64(f.W) * 0.10)
	xhi := int(float64(f.W) * 0.90)

	rows := make([]int, f.H)
	for y := bandTop; y < bandBottom; y++ {
		n := 0
		for x := xlo; x < xhi; x++ {
			if dist2(f.At(x, y), m.Bg) > tol2 {
				n++
			}
		}
		rows[y] = n
	}
	rowCut := int(float64(xhi-xlo) * 0.12)
	y1, y2, ok := centeredRun(rows, bandTop, bandBottom, rowCut, f.W/2, f.W)
	if !ok {
		return Detection{}, fmt.Errorf("no se encontró el sticker centrado en el modal")
	}

	cols := make([]int, f.W)
	for x := xlo; x < xhi; x++ {
		n := 0
		for y := y1; y < y2; y++ {
			if dist2(f.At(x, y), m.Bg) > tol2 {
				n++
			}
		}
		cols[x] = n
	}
	colCut := int(float64(y2-y1) * 0.15)
	x1, x2, ok := centeredRun(cols, xlo, xhi, colCut, f.W/2, f.W)
	if !ok {
		return Detection{}, fmt.Errorf("no se encontró el sticker centrado en el modal")
	}

	r := Rect{X: x1, Y: y1, W: x2 - x1, H: y2 - y1}
	if float64(r.X+r.W/2)-float64(f.W)/2 > float64(f.W)*0.10 ||
		float64(f.W)/2-float64(r.X+r.W/2) > float64(f.W)*0.10 {
		return Detection{}, fmt.Errorf("el bloque detectado no está centrado en el modal: %s", r)
	}
	if r.W < f.W/12 || r.H < f.H/20 {
		return Detection{}, fmt.Errorf("bloque detectado demasiado pequeño: %s", r)
	}
	return Detection{Rect: r, Modal: m}, nil
}

// centeredRun picks the contiguous run with the largest area whose centre is
// closest to the image centre. Distractors (comment stickers, toasts, icons)
// are rejected by the strict horizontal-centring requirement.
func centeredRun(counts []int, lo, hi, cut, center, width int) (int, int, bool) {
	bestStart, bestEnd, bestScore := -1, -1, -1.0
	inRun := false
	var s, sum int
	for i := lo; i <= hi; i++ {
		active := i < hi && counts[i] >= cut
		if active {
			if !inRun {
				s, sum, inRun = i, 0, true
			}
			sum += counts[i]
		} else if inRun {
			e := i
			c := float64(s+e) / 2
			score := float64(sum) / (1 + 0.02*absFloat(c-float64(center)))
			if sum > 0 && score > bestScore {
				bestScore, bestStart, bestEnd = score, s, e
			}
			inRun = false
		}
	}
	if bestStart < 0 {
		return 0, 0, false
	}
	return bestStart, bestEnd, true
}

func absFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// Accumulator holds the single-frame state of video pass 1.
type Accumulator struct {
	prev   []byte
	cur    []byte
	prevOK bool
	motion []uint16
	Modal  Modal
	frames int
	lowW   int
	lowH   int
}

func NewAccumulator(w, h int) *Accumulator {
	return &Accumulator{
		lowW: w, lowH: h,
		prev:   make([]byte, w*h),
		motion: make([]uint16, w*h),
	}
}

// Add consumes one low-resolution RGB24 frame, reusing all buffers.
func (a *Accumulator) Add(f *Frame) {
	a.cur = f.FillGray(a.cur)
	if a.prevOK {
		for i := range a.cur {
			d := int(a.cur[i])
			p := int(a.prev[i])
			if d > p+12 || p > d+12 {
				a.motion[i]++
			}
		}
	}
	copy(a.prev, a.cur)
	a.prevOK = true
	a.frames++
}

// DetectFrame produces the sticker rectangle in low-resolution coordinates
// by combining contrast against bgColor with temporal motion.
func DetectFrame(f *Frame, a *Accumulator, first *Frame) (Rect, error) {
	m := a.Modal
	bandTop, bandBottom := m.ContentBand()
	// Hard limits: the icon row above and the Save/Share row below. Nothing
	// outside this band can legally be the previewed sticker.
	buttonGap := max(2, int(float64(f.H)*0.02))
	if m.ButtonY > 0 {
		bandBottom = min(bandBottom, m.ButtonY-buttonGap)
	}
	if bandBottom <= bandTop+2 {
		return Rect{}, fmt.Errorf("banda de previsualización vacía")
	}
	tol := contrastTolerance(m.Dark, true)
	tol2 := tol * tol
	xlo := int(float64(f.W) * 0.15)
	xhi := int(float64(f.W) * 0.85)

	// Contrast against the sheet colour fixes the sticker's neighbourhood.
	// Pink UI pixels are never allowed to contribute: they belong to the
	// Save button, even if the band estimate drifts.
	contrastRows := make([]int, f.H)
	contrastCols := make([]int, f.W)
	for y := bandTop; y < bandBottom; y++ {
		for x := xlo; x < xhi; x++ {
			c := first.At(x, y)
			if isTikTokPink(c) {
				continue
			}
			if dist2(c, m.Bg) > tol2 {
				contrastRows[y]++
				contrastCols[x]++
			}
		}
	}
	rowCut := int(float64(xhi-xlo) * 0.12)
	y1, y2, ok := centeredRun(contrastRows, bandTop, bandBottom, rowCut, f.W/2, f.W)
	if !ok {
		return Rect{}, fmt.Errorf("no se encontró el sticker centrado en el video")
	}
	colCut := int(float64(y2-y1) * 0.15)
	x1, x2, ok := centeredRun(contrastCols, xlo, xhi, colCut, f.W/2, f.W)
	if !ok {
		return Rect{}, fmt.Errorf("no se encontró el sticker centrado en el video")
	}

	// Motion only restores edges that contrast cannot see (white on white or
	// black on black). It may extend the box by at most 8 low-res pixels and
	// never past the hard band or into the pink button.
	margin := 8
	ex1, ex2 := clamp(x1-margin, xlo, xhi), clamp(x2+margin, xlo, xhi)
	ey1, ey2 := clamp(y1-margin, bandTop, bandBottom), clamp(y2+margin, bandTop, bandBottom)
	rows := make([]int, f.H)
	cols := make([]int, f.W)
	for y := ey1; y < ey2; y++ {
		for x := ex1; x < ex2; x++ {
			if a.motion[y*f.W+x] >= 2 && !isTikTokPink(first.At(x, y)) {
				rows[y]++
				cols[x]++
			}
		}
	}
	motionCut := int(float64(ex2-ex1) * 0.12)
	if my1, my2, ok := centeredRun(rows, ey1, ey2, motionCut, f.W/2, f.W); ok {
		y1 = clamp(min(y1, my1), bandTop, y1+margin)
		y2 = clamp(max(y2, my2), y2-margin, bandBottom)
	}
	motionColCut := int(float64(y2-y1) * 0.15)
	if mx1, mx2, ok := centeredRun(cols, ex1, ex2, motionColCut, f.W/2, f.W); ok {
		x1 = clamp(min(x1, mx1), xlo, x1+margin)
		x2 = clamp(max(x2, mx2), x2-margin, xhi)
	}
	return Rect{X: x1, Y: y1, W: x2 - x1, H: y2 - y1}, nil
}

// ScaleRect maps a low-resolution rectangle back to the source resolution.
func ScaleRect(r Rect, srcW, srcH, lowW, lowH int) Rect {
	sx := float64(srcW) / float64(lowW)
	sy := float64(srcH) / float64(lowH)
	out := Rect{
		X: int(float64(r.X)*sx) - 2,
		Y: int(float64(r.Y)*sy) - 2,
		W: int(float64(r.W)*sx) + 4,
		H: int(float64(r.H)*sy) + 4,
	}
	if out.X < 0 {
		out.W += out.X
		out.X = 0
	}
	if out.Y < 0 {
		out.H += out.Y
		out.Y = 0
	}
	out.W = clamp(out.W, 8, srcW-out.X)
	out.H = clamp(out.H, 8, srcH-out.Y)
	return EvenRect(out)
}

// EvenRect rounds a rectangle to even coordinates for FFmpeg's crop filter.
func EvenRect(r Rect) Rect {
	r.X -= r.X % 2
	r.Y -= r.Y % 2
	r.W -= r.W % 2
	r.H -= r.H % 2
	return r
}

// CropRect returns the sticker pixels as a new RGBA image.
func CropRect(src *image.RGBA, r Rect) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, r.W, r.H))
	for y := 0; y < r.H; y++ {
		for x := 0; x < r.W; x++ {
			out.SetRGBA(x, y, src.RGBAAt(r.X+x, r.Y+y))
		}
	}
	return out
}

// LoadRGBAFrame reads one raw RGBA frame of the given size from r.
func LoadRGBAFrame(r interface{ Read([]byte) (int, error) }, w, h int) (*image.RGBA, error) {
	buf := make([]byte, w*h*4)
	if _, err := readFull(r, buf); err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	copy(img.Pix, buf)
	return img, nil
}

func readFull(r interface{ Read([]byte) (int, error) }, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := r.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
		if n == 0 {
			return total, fmt.Errorf("pipe cerrado prematuramente")
		}
	}
	return total, nil
}
