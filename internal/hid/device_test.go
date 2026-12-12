package hid

import (
	"context"
	"testing"
	"time"
)

// Decalre a witer by a helper function
func newTestWriter(t *testing.T) *HidrawWriter {
	t.Helper()
	writer := NewHidrawWriter(DefaultVendorID, DefaultProductID)
	t.Cleanup(func() {
		writer.Close()
	})
	return writer
}

func TestFindDevicePath(t *testing.T) {
	writer := newTestWriter(t)

	path, err := findDevicePath(writer.vendorID, writer.productID)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	if path == "" {
		t.Fatalf("Expected non-empty device path, got empty string")
	}

	t.Logf("Path found is: %s", path)
}

func TestEsureIsOpen(t *testing.T) {
	writer := newTestWriter(t)

	if err := writer.EnsureOpen(); err != nil {
		t.Fatalf("EnsureOpen failed: %v", err)
	}

	if writer.file == nil {
		t.Fatalf("expected writer.file to be non-nil after EnsureOpen")
	}
}

func TestSendFrame(t *testing.T) {
	writer := newTestWriter(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mask := []int{1, 0}
	colors := [][3]byte{
		{0xFF, 0xE0, 0x00},
		{0x00, 0xFF, 0x00},
	}
	updateInterval := 200 * time.Millisecond

	if err := writer.SendFrame(ctx, mask, colors, updateInterval); err != nil {
		t.Fatalf("SendFrame failed: %v", err)
	}
}

// Light the LCD screen
func TestSendFrameTimeOut(t *testing.T) {
	writer := newTestWriter(t)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	mask := []int{1, 0}
	colors := [][3]byte{
		{0xFF, 0xE0, 0x00},
		{0x00, 0xFF, 0x00},
	}
	updateInterval := 200 * time.Millisecond

	if err := writer.SendFrame(ctx, mask, colors, updateInterval); err != nil {
		t.Fatalf("SendFrame failed: %v", err)
	}
}

func TestProbeWSegment(t *testing.T) {
	writer := newTestWriter(t)

	bright := [3]byte{0xFF, 0xFF, 0xFF}
	for idx := 0; idx < 92; idx++ {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		mask := []int{idx}
		colors := [][3]byte{bright}

		if err := writer.SendFrame(ctx, mask, colors, 0); err != nil {
			cancel()
			t.Fatalf("idx %d: SendFrame failed: %v", idx, err)
		}
		cancel()

		t.Logf("probing index %d", idx)
		time.Sleep(400 * time.Millisecond)
	}
}

func TestFindTotalLEDs(t *testing.T) {
	const maxProbe = 200
	writer := newTestWriter(t)

	black := [3]byte{0x00, 0x00, 0x00}
	white := [3]byte{0xFF, 0xFF, 0xFF}

	for target := 0; target < maxProbe; target++ {
		mask := make([]int, maxProbe)
		colors := make([][3]byte, maxProbe)
		for i := 0; i < maxProbe; i++ {
			mask[i] = i
			colors[i] = black
		}
		colors[target] = white

		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		err := writer.SendFrame(ctx, mask, colors, 0)
		cancel()

		if err != nil {
			t.Fatalf("stopped at target=%d with error: %v", target, err)
		}

		t.Logf("probed target index %d", target)
		time.Sleep(150 * time.Millisecond)
	}
}
