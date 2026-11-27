<div align="center">

<img src="assets/banner.png" alt="ttsticker — TikTok sticker extractor for Go and FFmpeg" width="100%">

# ttsticker

**Extract TikTok stickers from screenshots and screen recordings — crop, remove the background, find the exact loop, export a clean asset.**

<p>
  <img alt="Go 1.24" src="https://img.shields.io/badge/Go-1.24-FFB3D9?style=flat-square&labelColor=151A23">
  <img alt="No CGO" src="https://img.shields.io/badge/CGO-disabled-B8FFE3?style=flat-square&labelColor=151A23">
  <img alt="FFmpeg 7" src="https://img.shields.io/badge/FFmpeg-7.x-C9B8FF?style=flat-square&labelColor=151A23">
  <img alt="Tests" src="https://img.shields.io/badge/tests-race%20clean-FFB3D9?style=flat-square&labelColor=151A23">
  <img alt="License MIT" src="https://img.shields.io/badge/license-MIT-B8FFE3?style=flat-square&labelColor=151A23">
  <img alt="Binary 2.5 MB" src="https://img.shields.io/badge/binary-2.5%20MB-C9B8FF?style=flat-square&labelColor=151A23">
</p>

A tiny, fast, dependency-light **TikTok sticker extractor** written in pure Go with FFmpeg/ffprobe.
No CGO, no OpenCV, no Python, no model runtime. One static binary and a short streaming pipeline.

</div>

---

## Why ttsticker

TikTok previews a sticker in a bottom sheet before you save or share it. Screenshots and screen
recordings of that sheet contain everything needed to rebuild the sticker — but also comments,
buttons, the feed, the sheet animation and compression noise.

`ttsticker` finds the preview structurally, crops it at native resolution, removes the modal
background with a strict border flood-fill, detects the exact animation loop and exports a neutral
asset ready for WhatsApp, Telegram, Discord or TikTok.

- **Pure Go + FFmpeg** — standard library only, `CGO_ENABLED=0`, static binary.
- **Structural UI detection** — panel edge, flag/X row and two symmetric pill buttons. It does not
  depend on the Save button being pink (`Guardar` vs grey `Usar`).
- **Strict background removal** — per-channel tolerance (5 PNG / 8 video) plus a perimeter gate,
  so dark artwork inside a sticker is never eaten.
- **Exact loop detection** — temporal autocorrelation on 64×64 grayscale frames, with the first
  deep local minimum and the smoothest start frame.
- **Streaming by design** — one reusable frame buffer; no frame folders, no full-video RAM load.
- **Neutral exports** — transparent PNG, animated WebP with alpha, GIF or MP4.

## Quick start

```bash
# 1. Build a small static binary
CGO_ENABLED=0 go build -ldflags="-s -w" -o ttsticker ./cmd/ttsticker

# 2. Extract from a screenshot
./ttsticker -i screenshot.jpg -o out/

# 3. Extract from a screen recording (animated WebP by default)
./ttsticker -i recording.mp4 -o out/
```

Requirements: **Go 1.24+** and **FFmpeg/ffprobe 7+** available on `PATH`.

## CLI

```text
ttsticker -i <input> -o <output-or-dir> [options]
```

| Flag | Default | Description |
|---|---|---|
| `-i` | — | Input screenshot (`jpg`, `png`) or recording (`mp4`, `mov`, `mkv`, `webm`, `avi`, `ts`, `3gp`) |
| `-o` | `<input>_sticker.<ext>` | Output file or directory |
| `-format` | `auto` | `auto`, `png`, `webp`, `gif`, `mp4` |
| `-bg` | `auto` | `auto`, `remove`, `keep`, `both` |
| `-no-loop` | `false` | Skip loop detection; export the clean stable range |
| `-maxdim` | `0` | Optional max side for animated WebP/GIF. `0` keeps native resolution |
| `-tol` | `0` | Override flood-fill per-channel tolerance (`0` = 5 image / 8 video) |
| `-debug` | `false` | Print modal anchors, bbox, stable range, loop and removal metrics to stderr |
| `-ffmpeg` / `-ffprobe` | `PATH` | Custom binary paths |

### Background policy

`-bg auto` keeps opaque stickers, removes dark-mode silhouettes and, in light mode, keeps both
the original crop and a transparent version when a real border was removed. Use `-bg keep` or
`-bg remove` to force one behaviour, or `-bg both` to always emit both variants.

### Output names

```text
out/photo_sticker.png
out/recording_sticker.webp
out/recording_sticker_nobg.webp   # when auto/both emits a transparent variant
```

## How it works

### 1. Structural modal detection

The detector never requires a coloured button. On the lower half of the frame it finds the sheet
background from clean margins (`x = 2–6%` and `94–98%`), then anchors the sheet with two fixed
TikTok structures:

1. **Flag + X row** — a small contrast cluster on the left, another on the right, and an empty
   background strip in the centre. Its bottom defines the hard `yMin`.
2. **Two symmetric pills** — left block `4–48%`, background gap `48–52%`, right block `52–96%`.
   Both may be grey (`Compartir` + `Usar`) or grey + pink. Its top defines the hard `yMax`.

The sticker is the centred content between those limits. Nothing outside `[yMin, yMax]` can enter
the crop, and pink UI pixels are explicitly excluded from the masks. `#FE2C55` is only an optional
fallback hint.

### 2. Strict background removal

A BFS flood-fill starts from the crop border and removes only pixels whose **maximum channel
difference** from the sampled modal colour is `<= 5` (PNG) or `<= 8` (H.264). Before running, the
outer 1 px ring must match the modal colour on at least 10% of its length; otherwise the sticker is
treated as a solid rectangle and left untouched. A 1 px feather softens the silhouette.

### 3. Stable range and exact loop

In video pass 1, the modal is trusted only when `yPanelTop` and the button row repeat within
**2 px** across consecutive frames. The stable range is tracked until the sheet starts moving again.
The crop and loop are computed only inside that range, which discards opening/closing animations.

Loop detection downsamples the crop to `64×64` grayscale at 15 fps, discards small start/end
margins, and minimises

```text
D(L) = 1/(N-L) * Σ MAD(F_t, F_{t+L})
```

The first deep local minimum is the period (not `2L`), and the start frame is the one with the
smallest `MAD(F_t, F_{t+L})` for the smoothest loop closure. If no clean cycle exists, the clean
stable range is exported and flagged as non-looping.

### 4. Streaming export

Pass 1 finds the modal and motion. Pass 2 analyses the loop at 64×64. Pass 3 encodes the final
asset, either directly with FFmpeg or through a decoder → Go flood-fill → encoder pipe when the
background is removed. Go keeps a single frame in memory at a time.

## Measured results

Validated on **31 real samples** (19 screenshots, 12 screen recordings, light and dark mode,
720×1640 / 720×1632, one 720×1400): **27 extracted, 4 comment-only captures correctly rejected**.

| Metric | Result |
|---|---|
| Screenshots with modal | 15 / 15 detected |
| Horizontal centring | 49.9–50.1% (one mid-screen chat sheet: 53.2%) |
| Videos with exact loop | 9 / 12 |
| Videos without a clean cycle | 3 (clean stable range exported) |
| Outputs generated | 33 files |
| Static binary | **2.5 MB**, stripped, `CGO_ENABLED=0` |
| Screenshot peak RAM | **17–19 MiB** RSS |
| Video peak RAM | **125–143 MiB** RSS / 80–97 MiB PSS* |

\* Video memory is dominated by this system's dynamically linked FFmpeg (shared libraries plus
full-resolution H.264 decoding). The Go side stays at a single frame buffer.

### Benchmarks

Measured with `go test -run '^$' -bench . -benchmem ./pkg/extractor` on an Intel Celeron 847.

| Benchmark | Time / op | Allocations |
|---|---:|---:|
| `DetectImage` (720×1640 synthetic) | 17.5 ms | 3 allocs, 20.7 KB |
| `FloodFill` (346×330 RGBA) | 7.0 ms | 4 allocs, 1.38 MB |
| `DetectLoop` (150 frames, 64×64) | 173 ms | 1 alloc, 640 B |

Full 31-sample table: [`docs/results.md`](docs/results.md).

### Sample detections

| Sample | BBox | Centre | Loop |
|---|---|---|---|
| `193920` dark | `[186,1000 346×330]` | 49.9% | t0=1.767 s, L=1.800 s |
| `084528` dark | `[188,1018 346×316]` | 50.1% | t0=4.500 s, L=0.467 s |
| `084514` mid-screen sheet | `[232,576 302×316]` | 53.2% | t0=1.233 s, L=1.267 s |
| `115210` light | `[186,1000 348×330]` | 50.0% | t0=2.833 s, L=5.733 s |
| `070543` grey `Usar` button | `[186,1000 348×328]` | 50.0% | t0=2.433 s, L=1.933 s |

## Tests

```bash
go vet ./...
go test -v -race ./...
go test -run '^$' -bench . -benchmem ./pkg/extractor
```

Coverage includes:

- synthetic light/dark screenshots with grey `Compartir` + `Usar` buttons and **zero pink pixels**;
- comment-only captures rejected;
- structural anchors (flag/X row, symmetric pills) and hard crop limits;
- strict flood-fill keeping `#2A2E35` and `#242424` artwork over a `#1E1E1E` modal;
- perimeter gate for solid stickers and interior-hole safety;
- synthetic loops, static clips, short clips and the `N/2` boundary case;
- integration over every file in `ejemplos/` and `nuevos-test/`.

## Project layout

```text
cmd/ttsticker/        CLI entry point
pkg/extractor/
  detect.go           structural modal, icon row, pill row, bbox, motion
  bgremove.go         strict border flood-fill + perimeter gate
  loop.go             temporal autocorrelation D(L)
  pipeline.go         streaming passes and FFmpeg export
  extractor_test.go   unit + integration tests
  bench_test.go       benchmarks
assets/               pastel-neon banner, icon and social preview
.github/workflows/    CI: vet, race tests, static build
```

## Limitations

- UI geometry is TikTok-specific: panel, flag/X row and two pills. Other apps are out of scope.
- A dynamically linked FFmpeg dominates video RSS; use a static FFmpeg or `-maxdim` if RAM is tight.
- Animated WebP/GIF encoders buffer frames internally; native resolution trades RAM for sharpness.
- Loop detection needs at least two visible cycles; otherwise the clean range is exported.

## License

MIT © 2026 [k4wai1](https://github.com/k4wai1)

---

<div align="center">
<sub>Built with Go, FFmpeg and a strict dislike of blurry stickers.</sub>
</div>
