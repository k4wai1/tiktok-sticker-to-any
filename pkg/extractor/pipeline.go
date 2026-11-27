package extractor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Options is the programmatic API of the extractor (usable from a Go bot).
type Options struct {
	Input, Output string
	Format        string // auto | png | webp | gif | mp4
	BG            string // auto | remove | keep | both
	NoLoop        bool
	Debug         bool
	FFmpeg        string
	FFprobe       string
	Tol           int // background flood-fill tolerance; 0 means 22
	MaxDim        int // max side for animated webp/gif; 0 means 160
}

// Result carries every measurement needed for logs and downstream converters.
type Result struct {
	Image           bool
	Dark            bool
	Bg              Color
	Rect            Rect
	Duration        float64
	T0, LoopLength  float64
	LoopFound       bool
	Static          bool
	RemovedFraction float64
	Action          string
	Outputs         []string
	Elapsed         time.Duration
}

type mediaInfo struct {
	IsVideo  bool
	Width    int
	Height   int
	Duration float64
	FPS      float64
}

type probeJSON struct {
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
	Streams []struct {
		CodecType  string `json:"codec_type"`
		CodecName  string `json:"codec_name"`
		Width      int    `json:"width"`
		Height     int    `json:"height"`
		RFrameRate string `json:"r_frame_rate"`
	} `json:"streams"`
}

func (o Options) ffmpeg() string {
	if o.FFmpeg != "" {
		return o.FFmpeg
	}
	return "ffmpeg"
}

func (o Options) ffprobe() string {
	if o.FFprobe != "" {
		return o.FFprobe
	}
	return "ffprobe"
}

func (o Options) debugf(format string, args ...any) {
	if o.Debug {
		fmt.Fprintf(os.Stderr, "[debug] "+format+"\n", args...)
	}
}

// toler returns the per-channel strict budget: 5 for stills, 8 for lossy
// video. The old default of 22 ate dark artwork that merely looked like the
// modal colour.
func (o Options) toler(video bool) int {
	if o.Tol > 0 {
		return o.Tol
	}
	if video {
		return 8
	}
	return 5
}

func ffArgs(args ...string) []string {
	return append([]string{
		"-y", "-v", "error", "-threads", "1",
		"-filter_threads", "1", "-filter_complex_threads", "1",
		"-probesize", "1M", "-analyzeduration", "1M",
	}, args...)
}

// maxDim is 0 by default: animated exports keep the native crop resolution.
// A positive value opts into bounded dimensions when RAM matters more than
// sharpness (libwebp and palettegen buffer every frame in memory).
func (o Options) maxDim() int { return o.MaxDim }

// animSize returns the bounded, even dimensions used by animated exports.
func animSize(r Rect, maxDim int) (int, int) {
	if maxDim <= 0 {
		return r.W, r.H
	}
	w, h := r.W, r.H
	if w >= h {
		h = int(math.Round(float64(h)*float64(maxDim)/float64(w)/2) * 2)
		w = maxDim
	} else {
		w = int(math.Round(float64(w)*float64(maxDim)/float64(h)/2) * 2)
		h = maxDim
	}
	if w < 2 {
		w = 2
	}
	if h < 2 {
		h = 2
	}
	return w, h
}

// animArgs returns a crop+scale+fps filter chain for memory-bounded formats.
func animArgs(r Rect, fps, maxDim int) string {
	w, h := animSize(r, maxDim)
	if maxDim <= 0 {
		return fmt.Sprintf("crop=%d:%d:%d:%d,fps=%d", r.W, r.H, r.X, r.Y, fps)
	}
	return fmt.Sprintf("crop=%d:%d:%d:%d,scale=%d:%d,fps=%d", r.W, r.H, r.X, r.Y, w, h, fps)
}

// probe inspects the input with a single lightweight ffprobe call.
func probe(o Options, path string) (mediaInfo, error) {
	var mi mediaInfo
	cmd := exec.Command(o.ffprobe(), "-v", "error", "-show_entries",
		"format=duration:stream=codec_type,codec_name,width,height,r_frame_rate",
		"-of", "json", path)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return mi, fmt.Errorf("ffprobe: %w: %s", err, stderr.String())
	}
	var p probeJSON
	if err := json.Unmarshal(out, &p); err != nil {
		return mi, err
	}
	mi.Duration, _ = strconv.ParseFloat(p.Format.Duration, 64)
	for _, s := range p.Streams {
		if s.CodecType != "video" {
			continue
		}
		mi.IsVideo = !strings.EqualFold(s.CodecName, "mjpeg") &&
			!strings.EqualFold(s.CodecName, "png")
		mi.Width, mi.Height = s.Width, s.Height
		if parts := strings.Split(s.RFrameRate, "/"); len(parts) == 2 {
			a, e1 := strconv.ParseFloat(parts[0], 64)
			b, e2 := strconv.ParseFloat(parts[1], 64)
			if e1 == nil && e2 == nil && b > 0 {
				mi.FPS = a / b
			}
		}
		break
	}
	if mi.Width <= 0 || mi.Height <= 0 {
		return mi, fmt.Errorf("no se pudo leer la resolución de %s", path)
	}
	if mi.IsVideo && mi.Duration <= 0 {
		return mi, fmt.Errorf("no se pudo leer la duración de %s", path)
	}
	return mi, nil
}

// Process runs the complete minimal extraction pipeline. Still images never
// spawn ffprobe: their type and size come from the Go decoder, which keeps the
// still-image path at one process and a few MB of private memory.
func Process(o Options) (Result, error) {
	start := time.Now()
	if isVideoPath(o.Input) {
		mi, err := probe(o, o.Input)
		if err != nil {
			return Result{}, err
		}
		return processVideo(o, mi, start)
	}
	return processImage(o, start)
}

func isVideoPath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v", ".mov", ".mkv", ".webm", ".avi", ".ts", ".3gp":
		return true
	}
	return false
}

func processImage(o Options, start time.Time) (Result, error) {
	res := Result{Image: true}
	fr, err := DecodeImage(o.Input)
	if err != nil {
		return res, err
	}
	d, err := DetectImage(fr)
	if err != nil {
		return res, err
	}
	res.Dark, res.Bg, res.Rect = d.Modal.Dark, d.Modal.Bg, d.Rect
	o.debugf("modal top=%d botón=%d fondo=%s modo=%s bbox=%s",
		d.Modal.Top, d.Modal.ButtonY, d.Modal.Bg.Hex(), modeName(d.Modal.Dark), d.Rect)

	full := fr.FrameToImage()
	crop := CropRect(full, d.Rect)
	transparent := cloneImage(crop)
	removed := RemoveBackground(transparent, d.Modal.Bg, o.toler(false))
	res.RemovedFraction = removed
	res.Action = DecideBG(o.BG, d.Modal.Dark, removed)
	o.debugf("fondo removido=%.1f%% acción=%s", removed*100, res.Action)

	primary, extra := resolveOutputs(o.Input, o.Output, ".png")
	switch res.Action {
	case "keep":
		if err := writePNG(primary, crop); err != nil {
			return res, err
		}
		res.Outputs = []string{primary}
	case "remove":
		if err := writePNG(primary, transparent); err != nil {
			return res, err
		}
		res.Outputs = []string{primary}
	default:
		if err := writePNG(primary, crop); err != nil {
			return res, err
		}
		if err := writePNG(extra, transparent); err != nil {
			return res, err
		}
		res.Outputs = []string{primary, extra}
	}
	res.Elapsed = time.Since(start)
	return res, nil
}

func modeName(dark bool) string {
	if dark {
		return "oscuro"
	}
	return "claro"
}

func cloneImage(src *image.RGBA) *image.RGBA {
	out := image.NewRGBA(src.Bounds())
	copy(out.Pix, src.Pix)
	return out
}

func writePNG(path string, img *image.RGBA) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

// processVideo implements the three streaming passes.
func processVideo(o Options, mi mediaInfo, start time.Time) (Result, error) {
	var res Result
	lowW := 360
	lowH := int(math.Round(float64(mi.Height)*float64(lowW)/float64(mi.Width)/2) * 2)

	// ---- Pass 1: modal + motion, one low-res frame at a time -------------
	vf := fmt.Sprintf("fps=2,scale=%d:-2", lowW)
	cmd := exec.Command(o.ffmpeg(), ffArgs("-i", o.Input, "-vf", vf,
		"-pix_fmt", "rgb24", "-f", "rawvideo", "pipe:1")...)
	var ferr bytes.Buffer
	cmd.Stderr = &ferr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return res, err
	}
	if err := cmd.Start(); err != nil {
		return res, err
	}
	fr := NewFrame(lowW, lowH)
	acc := NewAccumulator(lowW, lowH)
	var first, fallback *Frame
	stableT, stableEndT := 0.25, mi.Duration
	locked, havePrev, frames := false, false, 0
	var prev Modal
	for {
		if _, err := readFull(stdout, fr.Data); err != nil {
			if err == io.EOF {
				break
			}
			cmd.Process.Kill()
			cmd.Wait()
			return res, fmt.Errorf("pasada 1: %w", err)
		}
		frames++
		m, mErr := findModal(fr)
		if mErr == nil && fallback == nil {
			fallback = NewFrame(lowW, lowH)
			copy(fallback.Data, fr.Data)
		}
		if !locked {
			// The modal is trusted only once the pink Save button and the
			// sheet edge stay put for two consecutive frames. This discards
			// the sheet-sliding-in animation (e.g. 084514) from the motion
			// mask before the sticker box is measured.
			stable := mErr == nil && havePrev && modalStable(prev, m, lowH)
			if stable {
				locked = true
				stableT = float64(frames-1) / 2.0
				stableEndT = stableT
				prev = m
				first = NewFrame(lowW, lowH)
				copy(first.Data, fr.Data)
				acc.Modal = m
				o.debugf("pasada1: modal estable en frame %d top=%d botón=%d", frames, m.Top, m.ButtonY)
			} else {
				havePrev = mErr == nil
				if mErr == nil {
					prev = m
				}
			}
			continue
		}
		// Stop at the first unstable frame: the sheet is closing or moving,
		// so neither the motion mask nor the loop may use it.
		if mErr != nil || !modalStable(prev, m, lowH) {
			o.debugf("pasada1: modal inestable en frame %d, fin del tramo estable", frames)
			break
		}
		prev = m
		stableEndT = float64(frames-1) / 2.0
		acc.Add(fr)
	}
	stdout.Close()
	cmd.Wait()
	if !locked {
		if fallback == nil {
			return res, fmt.Errorf("no se encontró el modal de previsualización en el video")
		}
		m, err := findModal(fallback)
		if err != nil {
			return res, err
		}
		acc.Modal, first = m, fallback
		o.debugf("pasada1: sin estabilidad, usando primer modal válido (top=%d botón=%d)", m.Top, m.ButtonY)
	}
	o.debugf("pasada1: %d frames leídos, %d con movimiento útil", frames, acc.frames)
	o.debugf("pasada1: %d frames %dx%d modal top=%d botón=%d rosa=%v fondo=%s modo=%s",
		acc.frames, lowW, lowH, acc.Modal.Top, acc.Modal.ButtonY,
		acc.Modal.PinkFound, acc.Modal.Bg.Hex(), modeName(acc.Modal.Dark))
	lowRect, err := DetectFrame(first, acc, first)
	if err != nil {
		return res, err
	}
	res.Rect = ScaleRect(lowRect, mi.Width, mi.Height, lowW, lowH)
	res.Dark, res.Bg = acc.Modal.Dark, acc.Modal.Bg
	o.debugf("bbox baja=%s bbox original=%s centro=%.1f%%",
		lowRect, res.Rect, 100*float64(res.Rect.X+res.Rect.W/2)/float64(mi.Width))

	// ---- Pass 2: exact loop at 64x64 gray, 15 fps ------------------------
	// Start at the first stable sheet frame: exporting from t=0.25 would use
	// crop coordinates measured later, while the sheet was still sliding in.
	trim := math.Max(0.25, stableT)
	if trim > mi.Duration*0.5 {
		trim = mi.Duration * 0.5
	}
	usable := stableEndT - trim
	if usable < 0.5 {
		usable = mi.Duration - trim
	}
	if usable <= 0 {
		return res, fmt.Errorf("tramo estable demasiado corto para analizar el loop")
	}
	o.debugf("pasada1: tramo estable [%.3f, %.3f]s", trim, trim+usable)
	loopFPS := 15
	cropVF := fmt.Sprintf("crop=%d:%d:%d:%d", res.Rect.W, res.Rect.H, res.Rect.X, res.Rect.Y)
	cmd = exec.Command(o.ffmpeg(), ffArgs("-ss", fmt.Sprintf("%.3f", trim), "-i", o.Input,
		"-t", fmt.Sprintf("%.3f", usable), "-vf", cropVF+",scale=64:64,fps="+strconv.Itoa(loopFPS),
		"-pix_fmt", "gray", "-f", "rawvideo", "pipe:1")...)
	ferr.Reset()
	cmd.Stderr = &ferr
	stdout, err = cmd.StdoutPipe()
	if err != nil {
		return res, err
	}
	if err := cmd.Start(); err != nil {
		return res, err
	}
	loopData := make([]byte, 0, 64*64*128)
	buf := make([]byte, 64*64)
	for {
		if _, err := readFull(stdout, buf); err != nil {
			if err == io.EOF {
				break
			}
			cmd.Process.Kill()
			cmd.Wait()
			return res, fmt.Errorf("pasada 2: %w", err)
		}
		// 512 frames at 64x64 gray is ~2 MB; longer clips are sampled only
		// up to this bound so Go never retains an unbounded frame history.
		if len(loopData)+len(buf) > 64*64*512 {
			break
		}
		loopData = append(loopData, buf...)
	}
	stdout.Close()
	cmd.Wait()
	res.Duration = mi.Duration
	res.LoopFound = false
	if !o.NoLoop && len(loopData) >= 64*64*8 {
		li := DetectLoop(loopData, len(loopData)/(64*64), loopFPS, trim)
		res.LoopFound, res.Static = li.Found, li.Static
		res.T0, res.LoopLength = li.T0, li.Length
		o.debugf("pasada2: %d frames loop=%v estático=%v t0=%.3f L=%.3f MAD=%.2f",
			li.Frames, li.Found, li.Static, li.T0, li.Length, li.MAD)
	}
	if !res.LoopFound {
		res.T0, res.LoopLength = trim, usable
		o.debugf("sin loop exacto: usando tramo limpio t0=%.3f L=%.3f", res.T0, res.LoopLength)
	}
	if res.T0 < 0 {
		res.T0 = 0
	}
	if res.LoopLength <= 0 || res.T0+res.LoopLength > mi.Duration {
		res.LoopLength = mi.Duration - res.T0
	}

	// Sample one cropped frame to decide the background policy.
	removed, err := o.sampleRemoved(mi, res.Rect, res.T0, res.Bg)
	if err != nil {
		return res, err
	}
	res.RemovedFraction = removed
	res.Action = DecideBG(o.BG, res.Dark, removed)
	o.debugf("fondo removido=%.1f%% acción=%s", removed*100, res.Action)

	format := normalizeVideoFormat(o.Format)
	primary, extra := resolveOutputs(o.Input, o.Output, "."+format)
	switch res.Action {
	case "keep":
		if err := o.encodeKeep(mi, res.Rect, res.T0, res.LoopLength, format, primary); err != nil {
			return res, err
		}
		res.Outputs = []string{primary}
	case "remove":
		if err := o.encodeRemove(mi, res.Rect, res.T0, res.LoopLength, format, primary, res.Bg); err != nil {
			return res, err
		}
		res.Outputs = []string{primary}
	default:
		if err := o.encodeKeep(mi, res.Rect, res.T0, res.LoopLength, format, primary); err != nil {
			return res, err
		}
		if err := o.encodeRemove(mi, res.Rect, res.T0, res.LoopLength, format, extra, res.Bg); err != nil {
			return res, err
		}
		res.Outputs = []string{primary, extra}
	}
	res.Elapsed = time.Since(start)
	return res, nil
}

func normalizeVideoFormat(f string) string {
	switch f {
	case "gif", "webp", "mp4":
		return f
	default:
		return "webp"
	}
}

// sampleRemoved decodes exactly one cropped frame to measure how much of the
// sticker border is actual removable background.
func (o Options) sampleRemoved(mi mediaInfo, r Rect, t0 float64, bg Color) (float64, error) {
	cmd := exec.Command(o.ffmpeg(), ffArgs("-ss", fmt.Sprintf("%.3f", t0), "-i", o.Input,
		"-frames:v", "1", "-vf", fmt.Sprintf("crop=%d:%d:%d:%d", r.W, r.H, r.X, r.Y),
		"-pix_fmt", "rgba", "-f", "rawvideo", "pipe:1")...)
	var ferr bytes.Buffer
	cmd.Stderr = &ferr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	img, err := LoadRGBAFrame(stdout, r.W, r.H)
	cmd.Wait()
	if err != nil {
		return 0, fmt.Errorf("muestreo de fondo: %w: %s", err, ferr.String())
	}
	return RemoveBackground(img, bg, o.toler(true)), nil
}

func (o Options) encodeKeep(mi mediaInfo, r Rect, t0, length float64, format, out string) error {
	crop := fmt.Sprintf("crop=%d:%d:%d:%d,fps=15", r.W, r.H, r.X, r.Y)
	args := []string{"-ss", fmt.Sprintf("%.3f", t0), "-i", o.Input,
		"-t", fmt.Sprintf("%.3f", length)}
	switch format {
	case "gif":
		vf := animArgs(r, 12, o.maxDim())
		args = append(args, "-filter_complex",
			fmt.Sprintf("[0:v]%s,split[a][b];[a]palettegen=reserve_transparent=0[p];[b][p]paletteuse=dither=sierra2_4a", vf),
			"-loop", "0", "-an", "-sn", "-dn", out)
	case "mp4":
		args = append(args, "-vf", crop, "-c:v", "libx264", "-preset", "veryfast",
			"-crf", "22", "-pix_fmt", "yuv420p", "-movflags", "+faststart",
			"-an", "-sn", "-dn", out)
	default:
		args = append(args, "-vf", animArgs(r, 12, o.maxDim()), "-c:v", "libwebp",
			"-quality", "90", "-loop", "0", "-pix_fmt", "rgba", "-an", "-sn", "-dn", out)
	}
	return runFFmpeg(o, args)
}

func (o Options) encodeRemove(mi mediaInfo, r Rect, t0, length float64, format, out string, bg Color) error {
	w, h := r.W, r.H
	fps := 15
	vf := fmt.Sprintf("crop=%d:%d:%d:%d,fps=%d", r.W, r.H, r.X, r.Y, fps)
	if format != "mp4" {
		w, h = animSize(r, o.maxDim())
		fps = 12
		vf = animArgs(r, fps, o.maxDim())
	}
	dec := exec.Command(o.ffmpeg(), ffArgs("-ss", fmt.Sprintf("%.3f", t0), "-i", o.Input,
		"-t", fmt.Sprintf("%.3f", length),
		"-vf", vf,
		"-pix_fmt", "rgba", "-f", "rawvideo", "pipe:1")...)
	var decErr bytes.Buffer
	dec.Stderr = &decErr
	stdout, err := dec.StdoutPipe()
	if err != nil {
		return err
	}
	if err := dec.Start(); err != nil {
		return err
	}

	encArgs := []string{"-f", "rawvideo", "-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", w, h), "-r", strconv.Itoa(fps), "-i", "pipe:0"}
	switch format {
	case "gif":
		encArgs = append(encArgs, "-filter_complex",
			"[0:v]split[a][b];[a]palettegen=reserve_transparent=1:stats_mode=diff[p];[b][p]paletteuse=dither=bayer",
			"-loop", "0", "-an", "-sn", "-dn", out)
	case "mp4":
		encArgs = append(encArgs, "-c:v", "libx264", "-preset", "veryfast",
			"-crf", "22", "-pix_fmt", "yuv420p", "-movflags", "+faststart",
			"-an", "-sn", "-dn", out)
	default:
		encArgs = append(encArgs, "-c:v", "libwebp", "-quality", "90",
			"-loop", "0", "-pix_fmt", "rgba", "-an", "-sn", "-dn", out)
	}
	enc := exec.Command(o.ffmpeg(), ffArgs(encArgs...)...)
	var encErr bytes.Buffer
	enc.Stderr = &encErr
	stdin, err := enc.StdinPipe()
	if err != nil {
		dec.Process.Kill()
		dec.Wait()
		return err
	}
	if err := enc.Start(); err != nil {
		dec.Process.Kill()
		dec.Wait()
		return err
	}

	remover := NewFloodRemover(w, h)
	buf := make([]byte, w*h*4)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for {
		if _, err := readFull(stdout, buf); err != nil {
			if err == io.EOF {
				break
			}
			stdin.Close()
			enc.Process.Kill()
			dec.Process.Kill()
			enc.Wait()
			dec.Wait()
			return fmt.Errorf("pasada 3 (decoder): %w: %s", err, decErr.String())
		}
		copy(img.Pix, buf)
		remover.Apply(img, bg, o.toler(true))
		if format == "mp4" {
			Composite(img, bg)
		}
		if _, err := stdin.Write(img.Pix); err != nil {
			stdin.Close()
			dec.Process.Kill()
			dec.Wait()
			enc.Wait()
			return fmt.Errorf("pasada 3 (encoder): %w: %s", err, encErr.String())
		}
	}
	stdin.Close()
	dec.Wait()
	if err := enc.Wait(); err != nil {
		return fmt.Errorf("pasada 3 (encoder): %w: %s", err, encErr.String())
	}
	return nil
}

func runFFmpeg(o Options, args []string) error {
	cmd := exec.Command(o.ffmpeg(), ffArgs(args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, stderr.String())
	}
	return nil
}

// resolveOutputs returns the primary output path and the "_nobg" variant.
func resolveOutputs(input, out, ext string) (string, string) {
	base := strings.TrimSuffix(filepath.Base(input), filepath.Ext(input))
	primary := out
	if out == "" {
		primary = filepath.Join(filepath.Dir(input), base+"_sticker"+ext)
	} else if fi, err := os.Stat(out); err == nil && fi.IsDir() || strings.HasSuffix(out, string(os.PathSeparator)) {
		primary = filepath.Join(out, base+"_sticker"+ext)
	} else if filepath.Ext(out) == "" {
		primary = out + ext
	}
	extra := strings.TrimSuffix(primary, ext) + "_nobg" + ext
	return primary, extra
}
