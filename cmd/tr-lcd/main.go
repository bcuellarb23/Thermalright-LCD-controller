package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"ThermalRight-LCD/internal/controller"
	"ThermalRight-LCD/internal/hid"
	"ThermalRight-LCD/internal/metrics"
)

func main() {
	cfg := controller.DefaultConfig()

	var unitFlag string
	var gpuIndex int
	flag.DurationVar(&cfg.PollInterval, "interval", cfg.PollInterval, "telemetry polling interval (must be > 0)")
	flag.DurationVar(&cfg.CycleDuration, "cycle", cfg.CycleDuration, "CPU/GPU display cycle duration (0 disables cycling)")
	flag.DurationVar(&cfg.FramePace, "pace", cfg.FramePace, "HID continuation packet pacing interval")
	flag.StringVar(&unitFlag, "unit", "c", "temperature unit: c or f")
	flag.IntVar(&gpuIndex, "gpu", 0, "NVIDIA GPU index for NVML telemetry")
	flag.Parse()

	unit, err := controller.ParseTempUnit(unitFlag)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	cfg.TempUnit = unit

	if cfg.PollInterval <= 0 {
		fmt.Fprintf(os.Stderr, "invalid -interval %s: must be > 0\n", cfg.PollInterval)
		os.Exit(2)
	}
	if cfg.CycleDuration < 0 {
		fmt.Fprintf(os.Stderr, "invalid -cycle %s: must be >= 0\n", cfg.CycleDuration)
		os.Exit(2)
	}
	if cfg.FramePace < 0 {
		fmt.Fprintf(os.Stderr, "invalid -pace %s: must be >= 0\n", cfg.FramePace)
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, cfg, gpuIndex); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("tr-lcd failed", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg controller.Config, gpuIndex int) error {
	collector := metrics.NewCollector(metrics.WithGPUIndex(gpuIndex))
	defer func() {
		if err := collector.Close(); err != nil {
			slog.Warn("failed to close metrics collector", "err", err)
		}
	}()

	writer := hid.NewHidrawWriter(hid.DefaultVendorID, hid.DefaultProductID)
	defer func() {
		if err := writer.Close(); err != nil {
			slog.Warn("failed to close HID writer", "err", err)
		}
	}()

	slog.Info("starting tr-lcd",
		"interval", cfg.PollInterval,
		"cycle", cfg.CycleDuration,
		"unit", cfg.TempUnit.String(),
		"gpu", gpuIndex,
	)

	ctrl := controller.New(collector, writer, cfg)
	err := ctrl.Run(ctx)
	if errors.Is(err, context.Canceled) {
		slog.Info("shutting down tr-lcd")
	}
	return err
}
