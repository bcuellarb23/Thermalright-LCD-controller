package hid

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestParseHIDID(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantVID uint16
		wantPID uint16
		wantOK  bool
	}{
		{
			name:    "thermalright device",
			content: "DRIVER=hid-generic\nHID_ID=0003:00000416:00008001\nHID_NAME=TR\n",
			wantVID: 0x0416,
			wantPID: 0x8001,
			wantOK:  true,
		},
		{
			name:    "PID ending in hex D is not trimmed",
			content: "HID_ID=0003:00000416:0000800D\n",
			wantVID: 0x0416,
			wantPID: 0x800D,
			wantOK:  true,
		},
		{
			name:    "overflow 16-bit value rejected",
			content: "HID_ID=0003:00010416:00008001\n",
			wantOK:  false,
		},
		{
			name:    "missing HID_ID",
			content: "DRIVER=hid-generic\n",
			wantOK:  false,
		},
		{
			name:    "malformed fields",
			content: "HID_ID=0003:0416\n",
			wantOK:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vid, pid, ok := parseHIDID(tc.content)
			if ok != tc.wantOK || vid != tc.wantVID || pid != tc.wantPID {
				t.Fatalf("parseHIDID() = (%04x, %04x, %v), want (%04x, %04x, %v)",
					vid, pid, ok, tc.wantVID, tc.wantPID, tc.wantOK)
			}
		})
	}
}

func TestFindDevicePathWithRootsAndSendFrame(t *testing.T) {
	root := t.TempDir()
	sysDir := filepath.Join(root, "sys", "hidraw2", "device")
	devDir := filepath.Join(root, "dev")
	if err := os.MkdirAll(sysDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sysDir, "uevent"), []byte("HID_ID=0003:00000416:00008001\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	devPath := filepath.Join(devDir, "hidraw2")
	if err := os.WriteFile(devPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	w := NewHidrawWriter(DefaultVendorID, DefaultProductID)
	w.sysGlob = filepath.Join(root, "sys", "hidraw*")
	w.devDir = devDir
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
		// Close must be idempotent.
		if err := w.Close(); err != nil {
			t.Errorf("second Close() error = %v", err)
		}
	})

	mask, colors := singleLEDFrame(84, 0, RGB{0xAA, 0xBB, 0xCC})
	if err := w.SendFrame(context.Background(), mask, colors, 0); err != nil {
		t.Fatalf("SendFrame() error = %v", err)
	}

	gotBytes, err := os.ReadFile(devPath)
	if err != nil {
		t.Fatalf("read written device file: %v", err)
	}

	stream, err := BuildLEDStream(mask, colors)
	if err != nil {
		t.Fatal(err)
	}
	var wantBytes []byte
	for _, pkt := range EncodePackets(stream) {
		wantBytes = append(wantBytes, pkt...)
	}
	if !bytes.Equal(gotBytes, wantBytes) {
		t.Fatalf("written bytes mismatch: got %d bytes, want %d bytes", len(gotBytes), len(wantBytes))
	}

	// Cancelled context must fail before writing.
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := w.SendFrame(cancelledCtx, mask, colors, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled SendFrame() error = %v, want context.Canceled", err)
	}
}

func TestSingleLEDFrame(t *testing.T) {
	const total = 140
	white := RGB{0xFF, 0xFF, 0xFF}

	for _, active := range []int{0, 62, 123, 139} {
		mask, colors := singleLEDFrame(total, active, white)
		stream, err := BuildLEDStream(mask, colors)
		if err != nil {
			t.Fatalf("active=%d: BuildLEDStream error: %v", active, err)
		}
		if len(stream) != total*3 {
			t.Fatalf("active=%d: got stream len %d, want %d", active, len(stream), total*3)
		}
		for i := 0; i < total; i++ {
			off := i * 3
			got := RGB{stream[off], stream[off+1], stream[off+2]}
			want := RGB{}
			if i == active {
				want = white
			}
			if got != want {
				t.Fatalf("active=%d: LED %d got %x, want %x", active, i, got, want)
			}
		}
	}
}

func singleLEDFrame(total, activeIdx int, color RGB) ([]bool, []RGB) {
	mask := make([]bool, total)
	colors := make([]RGB, total)
	if activeIdx >= 0 && activeIdx < total {
		mask[activeIdx] = true
		colors[activeIdx] = color
	}
	return mask, colors
}

func requireHardware(t *testing.T) *HidrawWriter {
	t.Helper()
	if os.Getenv("TR_LCD_HARDWARE_TEST") == "" {
		t.Skip("skipping live HID hardware test (set TR_LCD_HARDWARE_TEST=1 to enable)")
	}
	writer := NewHidrawWriter(DefaultVendorID, DefaultProductID)
	t.Cleanup(func() { _ = writer.Close() })
	return writer
}

func envInt(t *testing.T, key string, defaultVal int) int {
	t.Helper()
	raw := os.Getenv(key)
	if raw == "" {
		return defaultVal
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		t.Fatalf("invalid %s=%q: %v", key, raw, err)
	}
	return v
}

func TestHardwareDeviceDiscoveryAndOpen(t *testing.T) {
	writer := requireHardware(t)

	path, err := findDevicePath(writer.vendorID, writer.productID)
	if err != nil {
		t.Fatalf("findDevicePath() error: %v", err)
	}
	t.Logf("found device at %s", path)

	if err := writer.EnsureOpen(); err != nil {
		t.Fatalf("EnsureOpen() error: %v", err)
	}
	if writer.file == nil {
		t.Fatal("expected writer.file to be non-nil after EnsureOpen")
	}
}

// TestProbeLEDLayout lights one LED index at a time on real hardware to map LCD segments.
//
// Example usage:
//
//	TR_LCD_HARDWARE_TEST=1 go test -v -run TestProbeLEDLayout ./internal/hid
//	TR_LCD_HARDWARE_TEST=1 LED_START=45 LED_END=69 LED_HOLD_MS=1000 go test -v -run TestProbeLEDLayout ./internal/hid
func TestProbeLEDLayout(t *testing.T) {
	writer := requireHardware(t)

	total := envInt(t, "LED_TOTAL", 84)
	if total < 1 {
		t.Fatalf("LED_TOTAL must be >= 1, got %d", total)
	}
	start := envInt(t, "LED_START", 0)
	end := envInt(t, "LED_END", total-1)
	if start < 0 || end < start || end >= total {
		t.Fatalf("invalid range: LED_START=%d LED_END=%d LED_TOTAL=%d", start, end, total)
	}

	hold := time.Duration(envInt(t, "LED_HOLD_MS", 600)) * time.Millisecond
	pace := time.Duration(envInt(t, "LED_PACE_MS", 100)) * time.Millisecond

	colorHex := os.Getenv("LED_COLOR")
	if colorHex == "" {
		colorHex = "ffffff"
	}
	color, err := ParseHexRGB(colorHex)
	if err != nil {
		t.Fatalf("invalid LED_COLOR=%q: %v", colorHex, err)
	}

	frameTimeout := max(2*time.Second, pace*2)
	send := func(activeIdx int) error {
		mask, colors := singleLEDFrame(total, activeIdx, color)
		ctx, cancel := context.WithTimeout(context.Background(), frameTimeout)
		defer cancel()
		return writer.SendFrame(ctx, mask, colors, pace)
	}

	if err := send(-1); err != nil {
		t.Fatalf("failed to clear display before probe: %v", err)
	}
	t.Cleanup(func() { _ = send(-1) })
	time.Sleep(300 * time.Millisecond)

	t.Logf("Probing LEDs %d..%d (total=%d, hold=%s, pace=%s, color=#%02x%02x%02x)",
		start, end, total, hold, pace, color[0], color[1], color[2])

	for idx := start; idx <= end; idx++ {
		if err := send(idx); err != nil {
			t.Fatalf("LED %d: SendFrame failed: %v", idx, err)
		}
		t.Logf("LED %3d / %d ON", idx, end)
		time.Sleep(hold)
	}
}

// TestVerifyLayoutDigits lights every digit group with distinct numbers and colors
// in a single frame on real hardware to verify digit order, 7-segment bar order, and RGB order.
//
//	TR_LCD_HARDWARE_TEST=1 go test -v -run TestVerifyLayoutDigits ./internal/hid
func TestVerifyLayoutDigits(t *testing.T) {
	writer := requireHardware(t)

	// Segment order: [bl, bot, br, mid, tl, top, tr]
	digits := [10][7]uint8{
		0: {1, 1, 1, 0, 1, 1, 1},
		1: {0, 0, 1, 0, 0, 0, 1},
		2: {1, 1, 0, 1, 0, 1, 1},
		3: {0, 1, 1, 1, 0, 1, 1},
		4: {0, 0, 1, 1, 1, 0, 1},
		5: {0, 1, 1, 1, 1, 1, 0},
		6: {1, 1, 1, 1, 1, 1, 0},
		7: {0, 0, 1, 0, 0, 1, 1},
		8: {1, 1, 1, 1, 1, 1, 1},
		9: {0, 1, 1, 1, 1, 1, 1},
	}

	const total = 84
	mask := make([]bool, total)
	colors := make([]RGB, total)

	setDigit := func(idxs [7]int, val int, c RGB) {
		for seg, on := range digits[val] {
			if on != 0 {
				mask[idxs[seg]] = true
				colors[idxs[seg]] = c
			}
		}
	}
	setIcon := func(idx int, c RGB) {
		mask[idx] = true
		colors[idx] = c
	}

	red := RGB{0xFF, 0x00, 0x00}
	green := RGB{0x00, 0xFF, 0x00}
	blue := RGB{0x00, 0x00, 0xFF}
	white := RGB{0xFF, 0xFF, 0xFF}

	// 3-digit temperature zone (45..67): RED "123"
	setDigit([7]int{45, 46, 47, 48, 49, 50, 52}, 1, red)
	setDigit([7]int{53, 54, 55, 56, 57, 58, 60}, 2, red)
	setDigit([7]int{61, 62, 63, 64, 65, 66, 67}, 3, red)

	// 2-digit power zone (70..83): GREEN "45"
	setDigit([7]int{70, 71, 72, 73, 74, 75, 76}, 4, green)
	setDigit([7]int{77, 78, 79, 80, 81, 82, 83}, 5, green)

	// 4-digit MHz zone (17..44): BLUE "6789"
	setDigit([7]int{40, 39, 38, 41, 44, 43, 42}, 6, blue)
	setDigit([7]int{33, 32, 31, 34, 37, 36, 35}, 7, blue)
	setDigit([7]int{26, 25, 24, 27, 30, 29, 28}, 8, blue)
	setDigit([7]int{19, 18, 17, 20, 23, 22, 21}, 9, blue)

	// Usage % zone (1..15): WHITE "123"
	setIcon(15, white)
	setDigit([7]int{10, 9, 8, 11, 14, 13, 12}, 2, white)
	setDigit([7]int{3, 2, 1, 4, 7, 6, 5}, 3, white)

	// Icons: %, MHz, CPU, GPU, °C
	for _, idx := range []int{0, 16, 51, 59, 69} {
		setIcon(idx, white)
	}

	hold := time.Duration(envInt(t, "LED_HOLD_MS", 8000)) * time.Millisecond
	pace := time.Duration(envInt(t, "LED_PACE_MS", 100)) * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := writer.SendFrame(ctx, mask, colors, pace); err != nil {
		t.Fatalf("SendFrame failed: %v", err)
	}
	t.Logf("Showing RED=123, GREEN=45, BLUE=6789, WHITE=123%% for %s", hold)
	time.Sleep(hold)
}
