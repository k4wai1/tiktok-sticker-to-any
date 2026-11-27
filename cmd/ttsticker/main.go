// ttsticker extrae el sticker previsualizado en el modal inferior de TikTok
// desde una captura o grabación de pantalla, usando solo Go y FFmpeg.
//
//	ttsticker -i captura.jpg -o salida.png [-format png] [-bg auto|remove|keep|both]
//	ttsticker -i grabacion.mp4 -o salida.webp [-format auto|webp|gif|mp4] [-no-loop] [-debug]
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/k4wai1/tiktok-sticker-to-any/pkg/extractor"
)

func main() {
	var o extractor.Options
	flag.StringVar(&o.Input, "i", "", "archivo de entrada (captura JPG/PNG o grabación MP4)")
	flag.StringVar(&o.Output, "o", "", "archivo o directorio de salida")
	flag.StringVar(&o.Format, "format", "auto", "auto|png|webp|gif|mp4")
	flag.StringVar(&o.BG, "bg", "auto", "auto|remove|keep|both")
	flag.BoolVar(&o.NoLoop, "no-loop", false, "no detectar el loop; exportar el tramo limpio completo")
	flag.BoolVar(&o.Debug, "debug", false, "imprimir métricas de detección en stderr")
	flag.IntVar(&o.Tol, "tol", 0, "tolerancia por canal del flood-fill (por defecto 5 imagen / 8 video)")
	flag.IntVar(&o.MaxDim, "maxdim", 0, "lado máximo opcional de webp/gif animados (0 = resolución nativa)")
	flag.StringVar(&o.FFmpeg, "ffmpeg", "", "ruta al binario ffmpeg")
	flag.StringVar(&o.FFprobe, "ffprobe", "", "ruta al binario ffprobe")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Uso: ttsticker -i <entrada> -o <salida_o_dir> [opciones]\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if o.Input == "" {
		flag.Usage()
		os.Exit(2)
	}

	res, err := extractor.Process(o)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}

	kind := "video"
	if res.Image {
		kind = "imagen"
	}
	fmt.Printf("entrada: %s (%s)\n", o.Input, kind)
	fmt.Printf("modal: %s fondo=%s bbox=%s\n", modeName(res.Dark), res.Bg.Hex(), res.Rect)
	if !res.Image {
		fmt.Printf("duración: %.3fs t0=%.3fs loop=%.3fs detectado=%v\n",
			res.Duration, res.T0, res.LoopLength, res.LoopFound)
		if res.Static {
			fmt.Println("nota: contenido estático, sin ciclo de animación")
		}
	}
	fmt.Printf("fondo eliminado: %.1f%% acción=%s\n", res.RemovedFraction*100, res.Action)
	for _, path := range res.Outputs {
		fmt.Println("salida:", path)
	}
	fmt.Printf("tiempo: %s\n", res.Elapsed.Round(time.Millisecond))
}

func modeName(dark bool) string {
	if dark {
		return "oscuro"
	}
	return "claro"
}
