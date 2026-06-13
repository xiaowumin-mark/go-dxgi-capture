package main

import (
	"context"
	"flag"
	"image/png"
	"log"
	"os"
	"time"

	dxgicap "github.com/xiaowumin-mark/go-dxgi-capture"
)

func main() {
	var output string
	var backend string
	flag.StringVar(&output, "out", "screenshot.png", "output PNG path")
	flag.StringVar(&backend, "backend", string(dxgicap.BackendAuto), "backend: auto, native, or cgo")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	capturer, err := dxgicap.OpenPrimary(ctx,
		dxgicap.WithBackend(dxgicap.Backend(backend)),
		dxgicap.WithAutoRecover(true),
	)
	if err != nil {
		log.Fatal(err)
	}
	defer capturer.Close()

	img, err := capturer.Snapshot(ctx)
	if err != nil {
		log.Fatal(err)
	}

	file, err := os.Create(output)
	if err != nil {
		log.Fatal(err)
	}
	defer file.Close()

	if err := png.Encode(file, img); err != nil {
		log.Fatal(err)
	}
}
