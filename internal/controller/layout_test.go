package controller

import (
	"fmt"
	"testing"

	"ThermalRight-LCD/internal/metrics"
)

func TestLayoutCoversAll84LEDsUniquely(t *testing.T) {
	seen := make(map[int]string, TotalLEDs)
	record := func(idx int, label string) {
		t.Helper()
		if idx < 0 || idx >= TotalLEDs {
			t.Fatalf("LED index %d (%s) out of range [0,%d)", idx, label, TotalLEDs)
		}
		if prev, dup := seen[idx]; dup {
			t.Fatalf("LED index %d mapped twice: %s and %s", idx, prev, label)
		}
		seen[idx] = label
	}

	for d, segs := range tempDigits {
		for s, idx := range segs {
			record(idx, fmt.Sprintf("temp[%d,%d]", d, s))
		}
	}
	for d, segs := range powerDigits {
		for s, idx := range segs {
			record(idx, fmt.Sprintf("power[%d,%d]", d, s))
		}
	}
	for d, segs := range freqDigits {
		for s, idx := range segs {
			record(idx, fmt.Sprintf("freq[%d,%d]", d, s))
		}
	}
	for d, segs := range usageDigits {
		for s, idx := range segs {
			record(idx, fmt.Sprintf("usage[%d,%d]", d, s))
		}
	}

	for idx, label := range map[int]string{
		iconPercent: "%",
		iconUsage1:  "usage-100",
		iconMHz:     "MHz",
		iconCPU:     "CPU",
		iconGPU:     "GPU",
		iconTempF:   "F",
		iconTempC:   "C",
	} {
		record(idx, label)
	}

	if len(seen) != TotalLEDs {
		t.Fatalf("mapped %d unique LEDs, want %d", len(seen), TotalLEDs)
	}
}

func decodeDigit(mask []bool, idxs [7]int) (int, bool) {
	var bits [7]bool
	anyOn := false
	for seg, idx := range idxs {
		if mask[idx] {
			bits[seg] = true
			anyOn = true
		}
	}
	if !anyOn {
		return -1, true // blank (suppressed leading zero)
	}
	for d, pattern := range digitSegments {
		if bits == pattern {
			return d, true
		}
	}
	return -2, false
}

func assertDigits(t *testing.T, mask []bool, zone string, idxs [][7]int, want []int) {
	t.Helper()
	if len(idxs) != len(want) {
		t.Fatalf("%s: idxs len %d != want len %d", zone, len(idxs), len(want))
	}
	for i := range idxs {
		got, ok := decodeDigit(mask, idxs[i])
		if !ok {
			t.Fatalf("%s[%d]: invalid 7-segment pattern", zone, i)
		}
		if got != want[i] {
			t.Fatalf("%s[%d]: got digit %d, want %d (-1 means blank)", zone, i, got, want[i])
		}
	}
}

func TestRenderSnapshotCPUAndGPU(t *testing.T) {
	snap := metrics.Snapshot{
		CPUTempC: 65,
		CPUPower: 48,
		CPUFreq:  4250,
		CPUUsage: 37,
		GPUTempC: 72,
		GPUPower: 185, // should clamp to 99
		GPUFreq:  2610,
		GPUUsage: 100,
	}
	pal := DefaultPalette()

	// CPU in Celsius
	cpuMask, cpuColors := RenderSnapshot(snap, SourceCPU, TempUnitC, pal)
	if len(cpuMask) != TotalLEDs || len(cpuColors) != TotalLEDs {
		t.Fatalf("unexpected frame length: mask=%d colors=%d", len(cpuMask), len(cpuColors))
	}
	assertDigits(t, cpuMask, "cpu-temp", tempDigits[:], []int{-1, 6, 5})
	assertDigits(t, cpuMask, "cpu-power", powerDigits[:], []int{4, 8})
	assertDigits(t, cpuMask, "cpu-freq", freqDigits[:], []int{4, 2, 5, 0})
	assertDigits(t, cpuMask, "cpu-usage", usageDigits[:], []int{3, 7})
	if cpuMask[iconUsage1] {
		t.Fatal("expected usage hundreds '1' off for 37%")
	}
	if !cpuMask[iconCPU] || cpuMask[iconGPU] {
		t.Fatalf("expected CPU=true GPU=false, got CPU=%v GPU=%v", cpuMask[iconCPU], cpuMask[iconGPU])
	}
	if !cpuMask[iconTempC] || cpuMask[iconTempF] {
		t.Fatalf("expected C=true F=false, got C=%v F=%v", cpuMask[iconTempC], cpuMask[iconTempF])
	}
	if !cpuMask[iconMHz] || !cpuMask[iconPercent] {
		t.Fatal("expected MHz=true and %=true")
	}
	if cpuColors[iconCPU] != pal.Icons {
		t.Fatalf("CPU icon color = %x, want %x", cpuColors[iconCPU], pal.Icons)
	}
	if cpuColors[tempDigits[2][1]] != pal.Temp {
		t.Fatalf("temp color = %x, want %x", cpuColors[tempDigits[2][1]], pal.Temp)
	}
	if cpuColors[powerDigits[1][0]] != pal.Power {
		t.Fatalf("power color = %x, want %x", cpuColors[powerDigits[1][0]], pal.Power)
	}

	// GPU in Fahrenheit (72°C -> 162°F, power 185W -> clamped to 99W, usage 100%)
	gpuMask, gpuColors := RenderSnapshot(snap, SourceGPU, TempUnitF, pal)
	assertDigits(t, gpuMask, "gpu-temp-F", tempDigits[:], []int{1, 6, 2})
	assertDigits(t, gpuMask, "gpu-power-clamped", powerDigits[:], []int{9, 9})
	assertDigits(t, gpuMask, "gpu-freq", freqDigits[:], []int{2, 6, 1, 0})
	assertDigits(t, gpuMask, "gpu-usage-100", usageDigits[:], []int{0, 0})
	if !gpuMask[iconUsage1] {
		t.Fatal("expected usage hundreds '1' lit for 100%")
	}
	if gpuColors[iconUsage1] != pal.Usage {
		t.Fatalf("usage '1' color = %x, want %x", gpuColors[iconUsage1], pal.Usage)
	}
	if !gpuMask[iconGPU] || gpuMask[iconCPU] {
		t.Fatalf("expected GPU=true CPU=false, got GPU=%v CPU=%v", gpuMask[iconGPU], gpuMask[iconCPU])
	}
	if !gpuMask[iconTempF] || gpuMask[iconTempC] {
		t.Fatalf("expected F=true C=false, got F=%v C=%v", gpuMask[iconTempF], gpuMask[iconTempC])
	}
}

func TestRenderSnapshotZeroAndClamping(t *testing.T) {
	pal := DefaultPalette()

	zeroMask, _ := RenderSnapshot(metrics.Snapshot{}, SourceCPU, TempUnitC, pal)
	assertDigits(t, zeroMask, "zero-temp", tempDigits[:], []int{-1, -1, 0})
	assertDigits(t, zeroMask, "zero-power", powerDigits[:], []int{-1, 0})
	assertDigits(t, zeroMask, "zero-freq", freqDigits[:], []int{-1, -1, -1, 0})
	assertDigits(t, zeroMask, "zero-usage", usageDigits[:], []int{-1, 0})
	if zeroMask[iconUsage1] {
		t.Fatal("expected usage hundreds '1' off for 0%")
	}

	highSnap := metrics.Snapshot{
		CPUTempC: 1500,
		CPUPower: 500,
		CPUFreq:  12345,
		CPUUsage: 250,
	}
	highMask, _ := RenderSnapshot(highSnap, SourceCPU, TempUnitC, pal)
	assertDigits(t, highMask, "clamped-temp", tempDigits[:], []int{9, 9, 9})
	assertDigits(t, highMask, "clamped-power", powerDigits[:], []int{9, 9})
	assertDigits(t, highMask, "clamped-freq", freqDigits[:], []int{9, 9, 9, 9})
	assertDigits(t, highMask, "clamped-usage", usageDigits[:], []int{0, 0})
	if !highMask[iconUsage1] {
		t.Fatal("expected usage hundreds '1' on for clamped 100%")
	}
}

func TestParseTempUnit(t *testing.T) {
	cases := []struct {
		in      string
		want    TempUnit
		wantErr bool
	}{
		{in: "c", want: TempUnitC},
		{in: " Celsius ", want: TempUnitC},
		{in: "F", want: TempUnitF},
		{in: "fahrenheit", want: TempUnitF},
		{in: "k", wantErr: true},
	}
	for _, tc := range cases {
		got, err := ParseTempUnit(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseTempUnit(%q): expected error, got %v", tc.in, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("ParseTempUnit(%q) = (%v, %v), want (%v, nil)", tc.in, got, err, tc.want)
		}
	}
}

func TestCelsiusToFahrenheit(t *testing.T) {
	cases := []struct {
		c    uint32
		want uint32
	}{
		{0, 32},
		{25, 77},
		{50, 122},
		{72, 162},
		{100, 212},
	}
	for _, tc := range cases {
		if got := celsiusToFahrenheit(tc.c); got != tc.want {
			t.Errorf("celsiusToFahrenheit(%d) = %d, want %d", tc.c, got, tc.want)
		}
	}
}
