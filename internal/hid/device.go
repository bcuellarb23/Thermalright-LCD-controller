package hid

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultVendorID is the USB vendor ID for Thermalright LCD Controller
	DefaultVendorID uint16 = 0x0416
	// DefaultProductID is the USB product ID for the Thermalright LCD Controller
	DefaultProductID uint16 = 0x8001

	defaultHidrawGlob = "/sys/class/hidraw/hidraw*"
	defaultDevDir     = "/dev"
)

// Hidraw Witer manages discovering, opening, and writing multi-packet HID frames
// to a /dev/hidraw* device on Linux

type HidrawWriter struct {
	vendorID  uint16
	productID uint16
	path      string
	sysGlob   string
	devDir    string
	file      *os.File
}

// NewHidrawWriter creates a writer for the given USB VID and PID
func NewHidrawWriter(vendorID, productID uint16) *HidrawWriter {
	return &HidrawWriter{
		vendorID:  vendorID,
		productID: productID,
		sysGlob:   defaultHidrawGlob,
		devDir:    defaultDevDir,
	}
}

// FindDevicePath scans sysfs hidraw entries and returns the matching /dev/hidraw*
// path for vendorID and productID
func findDevicePath(vendorID, productID uint16) (string, error) {
	return findDevicePathWithRoots(vendorID, productID, defaultHidrawGlob, defaultDevDir)
}

func findDevicePathWithRoots(vendorID, productID uint16, sysGlob, devDir string) (string, error) {
	entries, err := filepath.Glob(sysGlob)
	if err != nil {
		return "", fmt.Errorf("Glob hidraw sysfs path: %w", err)
	}

	for _, sysPath := range entries {
		ueventBytes, err := os.ReadFile(filepath.Join(sysPath, "device", "uevent"))
		if err != nil {
			continue
		}

		vid, pid, ok := parseHIDID(string(ueventBytes))
		if ok && vid == vendorID && pid == productID {
			// nodeName is asigned with hidrawN
			nodeName := filepath.Base(sysPath)
			devPath := filepath.Join(devDir, nodeName)
			if _, err := os.Stat(devPath); err != nil {
				return "", fmt.Errorf("matched %s but stat %s failed: %w", sysPath, devPath, err)
			}
			return devPath, nil
		}
	}
	return "", fmt.Errorf("no hidraw device found for VID %04x PID %04x", vendorID, productID)
}

func parseHIDID(ueventContent string) (vid uint16, pid uint16, ok bool) {
	// Parse all lines and find the one with HID_ID
	for _, line := range strings.Split(ueventContent, "\n") {
		if !strings.HasPrefix(line, "HID_ID=") {
			continue
		}

		// use the line containing the target hidrawN
		rawVal := strings.Trim(line, "HID_ID=")
		parts := strings.Split(strings.TrimSpace(rawVal), ":")
		if len(parts) != 3 {
			return 0, 0, false
		}

		v, err := strconv.ParseUint(parts[1], 16, 32)
		if err != nil {
			return 0, 0, false
		}

		p, err := strconv.ParseUint(parts[2], 16, 32)
		if err != nil {
			return 0, 0, false
		}

		if v > 0xFFFF || p > 0xFFFF {
			return 0, 0, false
		}

		return uint16(v), uint16(p), true
	}
	return 0, 0, false
}

// EnsureOpen scans for the mathcing hidraw node if needed and opens it for writing
func (w *HidrawWriter) EnsureOpen() error {
	if w.file != nil {
		return nil
	}

	devPath := w.path
	if devPath == "" {
		found, err := findDevicePathWithRoots(w.vendorID, w.productID, w.sysGlob, w.devDir)
		if err != nil {
			return err
		}
		devPath = found
	}

	f, err := os.OpenFile(devPath, os.O_WRONLY, 0)
	if err != nil {
		return fmt.Errorf("Open %s: %w", devPath, err)
	}
	w.file = f
	return nil
}

// Write ensures the device is open and writes a single raw HID packet
func (w *HidrawWriter) Write(pkt []byte) error {
	if len(pkt) == 0 {
		return errors.New("Cannot write empty HID packet")
	}

	if err := w.EnsureOpen(); err != nil {
		return err
	}

	n, err := w.file.Write(pkt)
	if err != nil {
		w.Close()
		return fmt.Errorf("Write hidraw packet: %w", err)
	}

	if n != len(pkt) {
		w.Close()
		return io.ErrShortWrite
	}
	return nil
}

// SendFrame encodes the LED mask and colors into HID packets and writes them with inter-packet pacing
func (w *HidrawWriter) SendFrame(ctx context.Context, mask []int, colors [][3]byte, updateInterval time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	stream, err := BuildLEDStream(mask, colors)
	if err != nil {
		return err
	}

	packets, err := EncodePackets(stream)
	if err != nil {
		return err
	}

	if err := w.Write(packets[0]); err != nil {
		return err
	}

	contPackets := packets[1:]
	if len(contPackets) == 0 {
		return nil
	}

	paceDelay := updateInterval / time.Duration(10+len(contPackets))
	for _, pkt := range contPackets {
		if paceDelay > 0 {
			timer := time.NewTimer(paceDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		if err := w.Write(pkt); err != nil {
			return err
		}
	}
	return nil
}

// Close closes the undelying hidraw file descriptor if open
func (w *HidrawWriter) Close() {
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}
}
