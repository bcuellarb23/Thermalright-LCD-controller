package controller

import (
	"fmt"
	"strings"

	"ThermalRight-LCD/internal/hid"
	"ThermalRight-LCD/internal/metrics"
)

const (
	// TotalLEDs is the physical LED count for the Thermalright Phantom Spirit 120 Digital EVO (0416:8001).
	TotalLEDs = 84

	iconPercent = 0
	iconUsage1  = 15
	iconMHz     = 16
	iconCPU     = 51
	iconGPU     = 59
	iconTempF   = 68
	iconTempC   = 69

	maxTemp  = 999
	maxPower = 99
	maxFreq  = 9999
	maxUsage = 100
)

// Source selects which hardware telemetry set is currently displayed.
type Source uint8

const (
	SourceCPU Source = iota
	SourceGPU
)

func (s Source) String() string {
	switch s {
	case SourceCPU:
		return "cpu"
	case SourceGPU:
		return "gpu"
	default:
		return "unknown"
	}
}

func (s Source) next() Source {
	if s == SourceCPU {
		return SourceGPU
	}
	return SourceCPU
}

// TempUnit selects Celsius or Fahrenheit display.
type TempUnit uint8

const (
	TempUnitC TempUnit = iota
	TempUnitF
)

func (u TempUnit) String() string {
	switch u {
	case TempUnitC:
		return "C"
	case TempUnitF:
		return "F"
	default:
		return "unknown"
	}
}

// ParseTempUnit parses "c"/"celsius" or "f"/"fahrenheit" (case-insensitive) into a TempUnit.
func ParseTempUnit(s string) (TempUnit, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "c", "celsius":
		return TempUnitC, nil
	case "f", "fahrenheit":
		return TempUnitF, nil
	default:
		return TempUnitC, fmt.Errorf("invalid temperature unit %q: expected 'c' or 'f'", s)
	}
}

// Palette defines the RGB color for each display zone.
type Palette struct {
	Temp  hid.RGB
	Power hid.RGB
	Freq  hid.RGB
	Usage hid.RGB
	Icons hid.RGB
}

// DefaultPalette returns high-contrast default colors matching the hardware zones.
func DefaultPalette() Palette {
	return Palette{
		Temp:  hid.RGB{0xFF, 0x3B, 0x30}, // Red-orange for temperature
		Power: hid.RGB{0x00, 0xE6, 0x76}, // Green for watts/power
		Freq:  hid.RGB{0x29, 0x79, 0xFF}, // Blue for MHz frequency
		Usage: hid.RGB{0xFF, 0xFF, 0xFF}, // White for usage %
		Icons: hid.RGB{0xFF, 0xFF, 0xFF}, // White for unit & source icons
	}
}

// Seven-segment bitmasks in hardware segment order: [bl, bot, br, mid, tl, top, tr].
var digitSegments = [10][7]bool{
	0: {true, true, true, false, true, true, true},
	1: {false, false, true, false, false, false, true},
	2: {true, true, false, true, false, true, true},
	3: {false, true, true, true, false, true, true},
	4: {false, false, true, true, true, false, true},
	5: {false, true, true, true, true, true, false},
	6: {true, true, true, true, true, true, false},
	7: {false, false, true, false, false, true, true},
	8: {true, true, true, true, true, true, true},
	9: {false, true, true, true, true, true, true},
}

// Hardware-verified LED indices for each 7-segment digit in [bl, bot, br, mid, tl, top, tr] order.
var (
	// Temperature (3 digits, 45..67; CPU=51 and GPU=59 are wired between top and tr).
	tempDigits = [3][7]int{
		{45, 46, 47, 48, 49, 50, 52}, // hundreds
		{53, 54, 55, 56, 57, 58, 60}, // tens
		{61, 62, 63, 64, 65, 66, 67}, // ones
	}

	// Power / Watts (2 digits, 70..83).
	powerDigits = [2][7]int{
		{70, 71, 72, 73, 74, 75, 76}, // tens
		{77, 78, 79, 80, 81, 82, 83}, // ones
	}

	// Frequency in MHz (4 digits, 17..44; bottom row is horizontally flipped).
	freqDigits = [4][7]int{
		{40, 39, 38, 41, 44, 43, 42}, // thousands
		{33, 32, 31, 34, 37, 36, 35}, // hundreds
		{26, 25, 24, 27, 30, 29, 28}, // tens
		{19, 18, 17, 20, 23, 22, 21}, // ones
	}

	// Usage % (tens + ones, 1..14; hundreds "1" is iconUsage1 = 15; bottom row is horizontally flipped).
	usageDigits = [2][7]int{
		{10, 9, 8, 11, 14, 13, 12}, // tens
		{3, 2, 1, 4, 7, 6, 5},      // ones
	}
)

// BlankFrame returns an all-off 84-LED mask and color slice.
func BlankFrame() ([]bool, []hid.RGB) {
	return make([]bool, TotalLEDs), make([]hid.RGB, TotalLEDs)
}

// RenderSnapshot encodes a telemetry Snapshot for the given source (CPU or GPU)
// into an 84-LED mask and RGB color slice ready for hid.HidrawWriter.SendFrame.
func RenderSnapshot(snap metrics.Snapshot, source Source, unit TempUnit, palette Palette) ([]bool, []hid.RGB) {
	var tempC, powerW, freqMHz, usage uint32
	switch source {
	case SourceGPU:
		tempC = snap.GPUTempC
		powerW = snap.GPUPower
		freqMHz = snap.GPUFreq
		usage = snap.GPUUsage
	default:
		tempC = snap.CPUTempC
		powerW = snap.CPUPower
		freqMHz = snap.CPUFreq
		usage = snap.CPUUsage
	}

	tempVal := tempC
	if unit == TempUnitF {
		tempVal = celsiusToFahrenheit(tempC)
	}

	mask, colors := BlankFrame()

	renderNumber(mask, colors, tempDigits[:], min(tempVal, maxTemp), palette.Temp)
	renderNumber(mask, colors, powerDigits[:], min(powerW, maxPower), palette.Power)
	renderNumber(mask, colors, freqDigits[:], min(freqMHz, maxFreq), palette.Freq)
	renderUsage(mask, colors, min(usage, maxUsage), palette.Usage)

	setLED(mask, colors, iconPercent, palette.Icons)
	setLED(mask, colors, iconMHz, palette.Icons)
	if unit == TempUnitF {
		setLED(mask, colors, iconTempF, palette.Icons)
	} else {
		setLED(mask, colors, iconTempC, palette.Icons)
	}
	if source == SourceGPU {
		setLED(mask, colors, iconGPU, palette.Icons)
	} else {
		setLED(mask, colors, iconCPU, palette.Icons)
	}

	return mask, colors
}

func renderNumber(mask []bool, colors []hid.RGB, digits [][7]int, value uint32, color hid.RGB) {
	// Render right-to-left, always showing the ones digit and suppressing leading zeros.
	for i := len(digits) - 1; i >= 0; i-- {
		setDigit(mask, colors, digits[i], value%10, color)
		value /= 10
		if value == 0 {
			break
		}
	}
}

func renderUsage(mask []bool, colors []hid.RGB, usage uint32, color hid.RGB) {
	if usage >= 100 {
		setLED(mask, colors, iconUsage1, color)
		setDigit(mask, colors, usageDigits[0], (usage/10)%10, color)
		setDigit(mask, colors, usageDigits[1], usage%10, color)
		return
	}
	renderNumber(mask, colors, usageDigits[:], usage, color)
}

func setDigit(mask []bool, colors []hid.RGB, idxs [7]int, digit uint32, color hid.RGB) {
	if digit > 9 {
		return
	}
	for seg, on := range digitSegments[digit] {
		if on {
			setLED(mask, colors, idxs[seg], color)
		}
	}
}

func setLED(mask []bool, colors []hid.RGB, idx int, color hid.RGB) {
	if idx < 0 || idx >= len(mask) {
		return
	}
	mask[idx] = true
	colors[idx] = color
}

func celsiusToFahrenheit(c uint32) uint32 {
	return uint32((uint64(c)*9+2)/5 + 32)
}
