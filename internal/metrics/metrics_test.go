package metrics

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFindHWMonFile(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "hwmon0", "name"), "other\n")
	writeTestFile(t, filepath.Join(root, "hwmon0", "temp1_input"), "30000\n")
	writeTestFile(t, filepath.Join(root, "hwmon1", "name"), "amdgpu\n")
	writeTestFile(t, filepath.Join(root, "drm", "card0", "device", "hwmon", "hwmon2", "name"), "amdgpu\n")
	writeTestFile(t, filepath.Join(root, "drm", "card0", "device", "hwmon", "hwmon2", "temp1_input"), "62000\n")

	got, err := findHWMonFile(
		[]string{
			filepath.Join(root, "hwmon*"),
			filepath.Join(root, "drm", "card*", "device", "hwmon", "hwmon*"),
		},
		gpuHWMonDrivers,
		"temp*_input",
	)
	if err != nil {
		t.Fatalf("findHWMonFile() error = %v", err)
	}
	want := filepath.Join(root, "drm", "card0", "device", "hwmon", "hwmon2", "temp1_input")
	if got != want {
		t.Fatalf("findHWMonFile() = %q, want %q", got, want)
	}
}

func TestCollectorSnapshot(t *testing.T) {
	root := t.TempDir()

	// CPU hwmon + freq + /proc/stat + RAPL
	writeTestFile(t, filepath.Join(root, "hwmon0", "name"), "coretemp\n")
	writeTestFile(t, filepath.Join(root, "hwmon0", "temp1_input"), "51000\n")

	freqPath := filepath.Join(root, "scaling_cur_freq")
	writeTestFile(t, freqPath, "3800000\n")

	statPath := filepath.Join(root, "proc_stat")
	writeTestFile(t, statPath, "cpu  100 0 100 800 0 0 0 0\n")

	energyPath := filepath.Join(root, "rapl", "intel-rapl:0", "energy_uj")
	writeTestFile(t, filepath.Join(root, "rapl", "intel-rapl:0", "name"), "package-0\n")
	writeTestFile(t, energyPath, "20000000\n")

	// GPU sysfs hwmon
	writeTestFile(t, filepath.Join(root, "drm", "card0", "device", "hwmon", "hwmon1", "name"), "amdgpu\n")
	writeTestFile(t, filepath.Join(root, "drm", "card0", "device", "hwmon", "hwmon1", "temp1_input"), "63500\n")

	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	c := newCollectorWithConfig(collectorConfig{
		hwmonGlob:       filepath.Join(root, "hwmon*"),
		drmHWMonGlob:    filepath.Join(root, "drm", "card*", "device", "hwmon", "hwmon*"),
		thermalZoneGlob: filepath.Join(root, "thermal_zone*", "temp"),
		procStatPath:    statPath,
		cpuFreqPath:     freqPath,
		raplGlob:        filepath.Join(root, "rapl", "intel-rapl*"),
		now:             func() time.Time { return now },
		disableNVML:     true,
	})
	defer func() {
		if err := c.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
		// Verify Close is idempotent.
		if err := c.Close(); err != nil {
			t.Errorf("second Close() error = %v", err)
		}
	}()

	// First snapshot: instantaneous sensors populated, delta sensors are 0.
	snap1, err := c.Snapshot()
	if err != nil {
		t.Fatalf("first Snapshot() error = %v", err)
	}
	want1 := Snapshot{
		CPUTempC: 51,
		CPUUsage: 0,
		CPUFreq:  3800,
		CPUPower: 0,
		GPUTempC: 63,
	}
	if snap1 != want1 {
		t.Fatalf("first Snapshot() = %+v, want %+v", snap1, want1)
	}

	// Second snapshot after 1s: CPU usage = 50% (deltaTotal=200, deltaIdle=100), power = 45W.
	now = now.Add(time.Second)
	writeTestFile(t, statPath, "cpu  200 0 100 900 0 0 0 0\n")
	writeTestFile(t, energyPath, "65000000\n")

	snap2, err := c.Snapshot()
	if err != nil {
		t.Fatalf("second Snapshot() error = %v", err)
	}
	want2 := Snapshot{
		CPUTempC: 51,
		CPUUsage: 50,
		CPUFreq:  3800,
		CPUPower: 45,
		GPUTempC: 63,
	}
	if snap2 != want2 {
		t.Fatalf("second Snapshot() = %+v, want %+v", snap2, want2)
	}
}

func TestCollectorBestEffortErrors(t *testing.T) {
	root := t.TempDir()

	writeTestFile(t, filepath.Join(root, "hwmon0", "name"), "coretemp\n")
	writeTestFile(t, filepath.Join(root, "hwmon0", "temp1_input"), "not-a-number\n")

	freqPath := filepath.Join(root, "scaling_cur_freq")
	writeTestFile(t, freqPath, "4100000\n")

	statPath := filepath.Join(root, "proc_stat")
	writeTestFile(t, statPath, "cpu  100 0 100 800 0 0 0 0\n")

	c := newCollectorWithConfig(collectorConfig{
		hwmonGlob:    filepath.Join(root, "hwmon*"),
		procStatPath: statPath,
		cpuFreqPath:  freqPath,
		disableNVML:  true,
	})
	defer func() { _ = c.Close() }()

	snap, err := c.Snapshot()
	if err == nil {
		t.Fatal("expected error for corrupt CPU temp file")
	}
	if !strings.Contains(err.Error(), "cpu temp") {
		t.Fatalf("error = %q, want mention of cpu temp", err.Error())
	}
	if snap.CPUFreq != 4100 {
		t.Fatalf("CPUFreq = %d, want 4100 despite temp read error", snap.CPUFreq)
	}
}

func TestCollectorMissingSensors(t *testing.T) {
	root := t.TempDir()
	statPath := filepath.Join(root, "proc_stat")
	writeTestFile(t, statPath, "cpu  100 0 100 800 0 0 0 0\n")

	c := newCollectorWithConfig(collectorConfig{
		hwmonGlob:       filepath.Join(root, "none*"),
		drmHWMonGlob:    filepath.Join(root, "none*"),
		thermalZoneGlob: filepath.Join(root, "none*"),
		procStatPath:    statPath,
		cpuFreqPath:     filepath.Join(root, "missing_freq"),
		raplGlob:        filepath.Join(root, "none*"),
		disableNVML:     true,
	})
	defer func() { _ = c.Close() }()

	snap, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot() with missing optional sensors error = %v", err)
	}
	if snap != (Snapshot{}) {
		t.Fatalf("Snapshot() = %+v, want zero Snapshot", snap)
	}
}

func TestLiveCollectorSmoke(t *testing.T) {
	c := NewCollector(WithGPUIndex(0))
	defer func() {
		if err := c.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	}()

	snap, err := c.Snapshot()
	if err != nil {
		t.Logf("live host partial sensor error (expected on some hosts/sandboxes): %v", err)
	}
	t.Logf("live snapshot: %+v", snap)
}
