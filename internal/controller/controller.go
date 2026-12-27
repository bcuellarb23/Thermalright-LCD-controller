package controller

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"ThermalRight-LCD/internal/hid"
	"ThermalRight-LCD/internal/metrics"
)

const (
	defaultPollInterval   = 1 * time.Second
	defaultCycleDuration  = 5 * time.Second
	defaultFramePace      = 100 * time.Millisecond
	defaultBackoffInitial = 1 * time.Second
	defaultBackoffMax     = 15 * time.Second
	shutdownClearTimeout  = 500 * time.Millisecond
)

// MetricsReader provides point-in-time hardware telemetry snapshots.
type MetricsReader interface {
	Snapshot() (metrics.Snapshot, error)
}

// FrameWriter transmits encoded LED frames to the HID device.
type FrameWriter interface {
	SendFrame(ctx context.Context, mask []bool, colors []hid.RGB, updateInterval time.Duration) error
}

// Config configures the LCD controller loop.
type Config struct {
	PollInterval time.Duration
	// CycleDuration controls how often the display alternates between CPU and GPU views.
	// A value of 0 disables cycling and keeps InitialSource active; DefaultConfig sets 5s.
	CycleDuration  time.Duration
	FramePace      time.Duration
	TempUnit       TempUnit
	Palette        Palette
	InitialSource  Source
	BackoffInitial time.Duration
	BackoffMax     time.Duration
	Logger         *slog.Logger

	// now is injectable for deterministic tests; defaults to time.Now.
	now func() time.Time
}

// DefaultConfig returns sensible defaults for steady-state LCD operation.
func DefaultConfig() Config {
	return Config{
		PollInterval:   defaultPollInterval,
		CycleDuration:  defaultCycleDuration,
		FramePace:      defaultFramePace,
		TempUnit:       TempUnitC,
		Palette:        DefaultPalette(),
		InitialSource:  SourceCPU,
		BackoffInitial: defaultBackoffInitial,
		BackoffMax:     defaultBackoffMax,
		Logger:         slog.Default(),
		now:            time.Now,
	}
}

func normalizeConfig(cfg Config) Config {
	def := DefaultConfig()
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = def.PollInterval
	}
	if cfg.CycleDuration < 0 {
		cfg.CycleDuration = def.CycleDuration
	}
	if cfg.FramePace < 0 {
		cfg.FramePace = def.FramePace
	}
	if cfg.Palette == (Palette{}) {
		cfg.Palette = def.Palette
	}
	if cfg.BackoffInitial <= 0 {
		cfg.BackoffInitial = def.BackoffInitial
	}
	if cfg.BackoffMax < cfg.BackoffInitial {
		cfg.BackoffMax = max(def.BackoffMax, cfg.BackoffInitial)
	}
	if cfg.Logger == nil {
		cfg.Logger = def.Logger
	}
	if cfg.now == nil {
		cfg.now = def.now
	}
	return cfg
}

// Controller polls system telemetry, renders frames for the 84-LED layout,
// cycles between CPU and GPU views, and writes frames to the HID device with retry backoff.
type Controller struct {
	reader MetricsReader
	writer FrameWriter
	cfg    Config
}

// New creates a Controller with the given telemetry reader, HID writer, and config.
func New(reader MetricsReader, writer FrameWriter, cfg Config) *Controller {
	return &Controller{
		reader: reader,
		writer: writer,
		cfg:    normalizeConfig(cfg),
	}
}

// Run polls telemetry and drives the LCD until ctx is cancelled.
// On cancellation it makes a best-effort attempt to blank the display before returning ctx.Err().
func (c *Controller) Run(ctx context.Context) error {
	if c.reader == nil {
		return errors.New("controller: metrics reader is nil")
	}
	if c.writer == nil {
		return errors.New("controller: frame writer is nil")
	}

	source := c.cfg.InitialSource
	lastSwitch := c.cfg.now()
	var (
		backoff     time.Duration
		nextRetry   time.Time
		writeFailed bool
		lastSnapErr string
	)

	renderAndSend := func(now time.Time) {
		if c.cfg.CycleDuration > 0 && now.Sub(lastSwitch) >= c.cfg.CycleDuration {
			source = source.next()
			lastSwitch = now
		}

		snap, err := c.reader.Snapshot()
		if err != nil {
			if msg := err.Error(); msg != lastSnapErr {
				c.cfg.Logger.Warn("partial telemetry read error", "err", err)
				lastSnapErr = msg
			}
		} else if lastSnapErr != "" {
			c.cfg.Logger.Info("telemetry sensors recovered")
			lastSnapErr = ""
		}

		// Respect USB retry backoff while still polling telemetry so delta counters stay fresh.
		if !nextRetry.IsZero() && now.Before(nextRetry) {
			return
		}

		mask, colors := RenderSnapshot(snap, source, c.cfg.TempUnit, c.cfg.Palette)
		if err := c.writer.SendFrame(ctx, mask, colors, c.cfg.FramePace); err != nil {
			if ctx.Err() != nil {
				return
			}
			if backoff == 0 {
				backoff = c.cfg.BackoffInitial
			} else {
				backoff = min(backoff*2, c.cfg.BackoffMax)
			}
			nextRetry = now.Add(backoff)
			writeFailed = true
			c.cfg.Logger.Warn("failed to write HID frame; backing off",
				"err", err,
				"retry_in", backoff,
			)
			return
		}

		if writeFailed {
			c.cfg.Logger.Info("HID device connection recovered")
			writeFailed = false
		}
		backoff = 0
		nextRetry = time.Time{}
	}

	// Render an initial frame immediately instead of waiting for the first tick.
	renderAndSend(c.cfg.now())

	ticker := time.NewTicker(c.cfg.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			c.clearDisplay()
			return ctx.Err()
		case <-ticker.C:
			renderAndSend(c.cfg.now())
		}
	}
}

func (c *Controller) clearDisplay() {
	mask, colors := BlankFrame()
	clearCtx, cancel := context.WithTimeout(context.Background(), shutdownClearTimeout)
	defer cancel()
	if err := c.writer.SendFrame(clearCtx, mask, colors, c.cfg.FramePace); err != nil {
		c.cfg.Logger.Debug("best-effort display clear on shutdown failed", "err", err)
	}
}
