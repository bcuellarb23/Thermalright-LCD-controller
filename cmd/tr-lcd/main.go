package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"ThermalRight-LCD/internal/hid"
)

// TODO: Have to check main before installing
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatalf("tr-lcd failed: %v", err)
	}
}

func run(ctx context.Context) error {
	writer := hid.NewHidrawWriter(hid.DefaultVendorID, hid.DefaultProductID)
	defer writer.Close()

	interval := 500 * time.Millisecond
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	// Replace with real metrics/frame builder once ready.
	for {
		select {
		case <-ctx.Done():
			fmt.Println("\nShutting down tr-lcd...")
			return ctx.Err()
		case <-ticker.C:
			_ = writer
		}
	}
}
