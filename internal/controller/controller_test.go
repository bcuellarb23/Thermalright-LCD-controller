package controller

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"ThermalRight-LCD/internal/hid"
	"ThermalRight-LCD/internal/metrics"
)

type fakeReader struct {
	mu   sync.Mutex
	snap metrics.Snapshot
	err  error
}

func (f *fakeReader) Snapshot() (metrics.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snap, f.err
}

type sentFrame struct {
	mask   []bool
	colors []hid.RGB
	pace   time.Duration
}

type fakeWriter struct {
	mu      sync.Mutex
	frames  []sentFrame
	failErr error
	onSend  func(call int)
	calls   int
}

func (f *fakeWriter) SendFrame(ctx context.Context, mask []bool, colors []hid.RGB, updateInterval time.Duration) error {
	f.mu.Lock()
	f.calls++
	call := f.calls
	err := f.failErr
	onSend := f.onSend
	if err == nil {
		mCopy := append([]bool(nil), mask...)
		cCopy := append([]hid.RGB(nil), colors...)
		f.frames = append(f.frames, sentFrame{mask: mCopy, colors: cCopy, pace: updateInterval})
	}
	f.mu.Unlock()

	if onSend != nil {
		onSend(call)
	}
	return err
}

func (f *fakeWriter) getFrames() []sentFrame {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sentFrame(nil), f.frames...)
}

func (f *fakeWriter) setFailErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failErr = err
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestControllerCyclesCPUAndGPUAndClearsOnShutdown(t *testing.T) {
	reader := &fakeReader{
		snap: metrics.Snapshot{
			CPUTempC: 55,
			CPUPower: 40,
			CPUFreq:  4100,
			CPUUsage: 25,
			GPUTempC: 68,
			GPUPower: 95,
			GPUFreq:  2400,
			GPUUsage: 80,
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	now := time.Date(2026, 12, 27, 1, 0, 0, 0, time.UTC)

	writer := &fakeWriter{}
	writer.onSend = func(call int) {
		mu.Lock()
		switch call {
		case 1:
			now = now.Add(5 * time.Second)
		case 2:
			cancel()
		}
		mu.Unlock()
	}

	cfg := DefaultConfig()
	cfg.PollInterval = 5 * time.Millisecond
	cfg.CycleDuration = 5 * time.Second
	cfg.FramePace = 0
	cfg.Logger = discardLogger()
	cfg.now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}

	ctrl := New(reader, writer, cfg)
	if err := ctrl.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run() error = %v, want context.Canceled", err)
	}

	frames := writer.getFrames()
	if len(frames) < 3 {
		t.Fatalf("expected at least 3 frames (CPU, GPU, shutdown blank), got %d", len(frames))
	}

	if !frames[0].mask[iconCPU] || frames[0].mask[iconGPU] {
		t.Fatalf("frame 0: expected CPU icon lit, got CPU=%v GPU=%v", frames[0].mask[iconCPU], frames[0].mask[iconGPU])
	}
	assertDigits(t, frames[0].mask, "frame0-temp", tempDigits[:], []int{-1, 5, 5})

	if !frames[1].mask[iconGPU] || frames[1].mask[iconCPU] {
		t.Fatalf("frame 1: expected GPU icon lit, got CPU=%v GPU=%v", frames[1].mask[iconCPU], frames[1].mask[iconGPU])
	}
	assertDigits(t, frames[1].mask, "frame1-temp", tempDigits[:], []int{-1, 6, 8})

	last := frames[len(frames)-1]
	for i, on := range last.mask {
		if on {
			t.Fatalf("shutdown frame: expected all LEDs off, LED %d was on", i)
		}
	}
}

func TestControllerRecoversAfterWriteBackoff(t *testing.T) {
	reader := &fakeReader{
		snap: metrics.Snapshot{
			CPUTempC: 44,
			CPUPower: 20,
			CPUFreq:  3600,
			CPUUsage: 10,
		},
		err: errors.New("partial sensor read error"),
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	now := time.Date(2026, 12, 27, 1, 0, 0, 0, time.UTC)

	writer := &fakeWriter{failErr: errors.New("hid write failed")}
	writer.onSend = func(call int) {
		mu.Lock()
		defer mu.Unlock()
		switch call {
		case 1:
			now = now.Add(2 * time.Second)
			writer.setFailErr(nil)
		case 2:
			cancel()
		}
	}

	cfg := DefaultConfig()
	cfg.PollInterval = 5 * time.Millisecond
	cfg.CycleDuration = 0
	cfg.FramePace = 0
	cfg.BackoffInitial = 1 * time.Second
	cfg.BackoffMax = 4 * time.Second
	cfg.Logger = discardLogger()
	cfg.now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}

	ctrl := New(reader, writer, cfg)
	if err := ctrl.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run() error = %v, want context.Canceled", err)
	}

	frames := writer.getFrames()
	if len(frames) < 2 {
		t.Fatalf("expected recovery frame + shutdown clear, got %d frames", len(frames))
	}
	assertDigits(t, frames[0].mask, "recovered-temp", tempDigits[:], []int{-1, 4, 4})
}
