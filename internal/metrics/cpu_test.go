package metrics

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestReadCPUProcStat(t *testing.T) {
	dir := t.TempDir()

	t.Run("valid", func(t *testing.T) {
		p := filepath.Join(dir, "stat_valid")
		// user=100 nice=10 sys=40 idle=800 iowait=50 irq=0 softirq=0 steal=0 guest=5 guest_nice=1
		writeTestFile(t, p, "cpu  100 10 40 800 50 0 0 0 5 1\ncpu0 50 5 20 400 25 0 0 0 0 0\n")

		total, idle, err := readCPUProcStat(p)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if total != 1000 || idle != 850 {
			t.Fatalf("got total=%d idle=%d, want total=1000 idle=850", total, idle)
		}
	})

	t.Run("empty file does not panic", func(t *testing.T) {
		p := filepath.Join(dir, "stat_empty")
		writeTestFile(t, p, "")

		if _, _, err := readCPUProcStat(p); err == nil {
			t.Fatal("expected error for empty /proc/stat")
		}
	})

	t.Run("invalid prefix or field", func(t *testing.T) {
		p := filepath.Join(dir, "stat_bad")
		writeTestFile(t, p, "cpu  100 10 bad 800 50 0 0 0\n")

		if _, _, err := readCPUProcStat(p); err == nil {
			t.Fatal("expected error for non-numeric field")
		}
	})
}

func TestCPUUsageReader(t *testing.T) {
	statPath := filepath.Join(t.TempDir(), "stat")
	r := &cpuUsageReader{statPath: statPath}

	// Error on first read must not poison baseline state.
	if _, err := r.read(); err == nil {
		t.Fatal("expected error for missing stat file")
	}
	if r.initialized {
		t.Fatal("reader should not be initialized after failed read")
	}

	// First valid sample records baseline and returns 0.
	writeTestFile(t, statPath, "cpu  100 0 0 300 0 0 0 0\n")
	usage, err := r.read()
	if err != nil {
		t.Fatalf("first read: %v", err)
	}
	if usage != 0 {
		t.Fatalf("first read usage = %d, want 0", usage)
	}

	// Next sample: deltaTotal = 200, deltaIdle = 50 -> 75% busy.
	writeTestFile(t, statPath, "cpu  250 0 0 350 0 0 0 0\n")
	usage, err = r.read()
	if err != nil {
		t.Fatalf("second read: %v", err)
	}
	if usage != 75 {
		t.Fatalf("second read usage = %d, want 75", usage)
	}

	// Fractional usage rounds to nearest integer (deltaTotal=1000, deltaIdle=992 -> 0.8% -> 1%).
	writeTestFile(t, statPath, "cpu  258 0 0 1342 0 0 0 0\n")
	usage, err = r.read()
	if err != nil {
		t.Fatalf("fractional read: %v", err)
	}
	if usage != 1 {
		t.Fatalf("fractional usage = %d, want 1", usage)
	}

	// Non-monotonic / smaller total must not underflow.
	writeTestFile(t, statPath, "cpu  10 0 0 10 0 0 0 0\n")
	usage, err = r.read()
	if err != nil {
		t.Fatalf("non-monotonic read: %v", err)
	}
	if usage != 0 {
		t.Fatalf("non-monotonic usage = %d, want 0", usage)
	}
}

func TestCPUPowerReader(t *testing.T) {
	root := t.TempDir()

	// Create two RAPL entries: core (fallback) and package-0 (preferred).
	writeTestFile(t, filepath.Join(root, "intel-rapl:0:0", "name"), "core\n")
	writeTestFile(t, filepath.Join(root, "intel-rapl:0:0", "energy_uj"), "1000000\n")

	pkgDir := filepath.Join(root, "intel-rapl:0")
	energyPath := filepath.Join(pkgDir, "energy_uj")
	maxPath := filepath.Join(pkgDir, "max_energy_range_uj")
	writeTestFile(t, filepath.Join(pkgDir, "name"), "package-0\n")
	writeTestFile(t, energyPath, "10000000\n")
	writeTestFile(t, maxPath, "100000000\n")

	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	r := newCPUPowerReader(filepath.Join(root, "intel-rapl*"), func() time.Time { return now })
	if r == nil {
		t.Fatal("expected non-nil cpuPowerReader")
	}
	if r.energyPath != energyPath {
		t.Fatalf("selected %s, want %s", r.energyPath, energyPath)
	}

	// First sample returns 0.
	w, err := r.read()
	if err != nil || w != 0 {
		t.Fatalf("first read = (%d, %v), want (0, nil)", w, err)
	}

	// +65,000,000 uJ over 1s = 65W.
	now = now.Add(time.Second)
	writeTestFile(t, energyPath, "75000000\n")
	w, err = r.read()
	if err != nil || w != 65 {
		t.Fatalf("second read = (%d, %v), want (65, nil)", w, err)
	}

	// Wrap-around: prev=75M, max=100M, curr=15M -> delta=40M uJ over 2s = 20W.
	now = now.Add(2 * time.Second)
	writeTestFile(t, energyPath, "15000000\n")
	w, err = r.read()
	if err != nil || w != 20 {
		t.Fatalf("wrap read = (%d, %v), want (20, nil)", w, err)
	}

	// Sub-microsecond elapsed time must not divide by zero.
	now = now.Add(500 * time.Nanosecond)
	writeTestFile(t, energyPath, "16000000\n")
	w, err = r.read()
	if err != nil || w != 0 {
		t.Fatalf("sub-us read = (%d, %v), want (0, nil)", w, err)
	}

	// Wrap-around with maxUJ < prevEnergy must not underflow.
	now = now.Add(time.Second)
	writeTestFile(t, maxPath, "5000000\n")
	writeTestFile(t, energyPath, "1000000\n")
	w, err = r.read()
	if err != nil || w != 0 {
		t.Fatalf("underflow guard read = (%d, %v), want (0, nil)", w, err)
	}
}

func TestCPUReaderTempAndFreq(t *testing.T) {
	t.Run("hwmon skips dir without temp input", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, "hwmon0", "name"), "k10temp\n")
		writeTestFile(t, filepath.Join(root, "hwmon1", "name"), "k10temp\n")
		writeTestFile(t, filepath.Join(root, "hwmon1", "temp1_input"), "54250\n")

		freqPath := filepath.Join(root, "scaling_cur_freq")
		writeTestFile(t, freqPath, "4250000\n")

		r := newCPUReader(collectorConfig{
			hwmonGlob:   filepath.Join(root, "hwmon*"),
			cpuFreqPath: freqPath,
		})

		tempC, err := r.readTempC()
		if err != nil || tempC != 54 {
			t.Fatalf("readTempC() = (%d, %v), want (54, nil)", tempC, err)
		}

		freqMHz, err := r.readFreqMHz()
		if err != nil || freqMHz != 4250 {
			t.Fatalf("readFreqMHz() = (%d, %v), want (4250, nil)", freqMHz, err)
		}
	})

	t.Run("thermal zone fallback and negative clamp", func(t *testing.T) {
		root := t.TempDir()
		zonePath := filepath.Join(root, "thermal_zone0", "temp")
		writeTestFile(t, zonePath, "48900\n")

		r := newCPUReader(collectorConfig{
			hwmonGlob:       filepath.Join(root, "hwmon*"),
			thermalZoneGlob: filepath.Join(root, "thermal_zone*", "temp"),
		})

		tempC, err := r.readTempC()
		if err != nil || tempC != 48 {
			t.Fatalf("readTempC() = (%d, %v), want (48, nil)", tempC, err)
		}

		writeTestFile(t, zonePath, "-5000\n")
		tempC, err = r.readTempC()
		if err != nil || tempC != 0 {
			t.Fatalf("negative readTempC() = (%d, %v), want (0, nil)", tempC, err)
		}
	})
}

func TestLiveCPUUsageUnderLoad(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live CPU load test in -short mode")
	}
	c := NewCollector()
	defer func() { _ = c.Close() }()

	// Sample 1: initializes /proc/stat baseline (expected 0).
	baseTotal, baseIdle, err := readCPUProcStat(defaultProcStatPath)
	if err != nil {
		t.Fatalf("readCPUProcStat baseline: %v", err)
	}
	snapBase, _ := c.Snapshot()
	t.Logf("baseline snapshot: CPUUsage=%d%% (total=%d idle=%d)", snapBase.CPUUsage, baseTotal, baseIdle)

	// Sample 2: brief idle window (~300ms).
	time.Sleep(300 * time.Millisecond)
	idleTotal, idleIdle, err := readCPUProcStat(defaultProcStatPath)
	if err != nil {
		t.Fatalf("readCPUProcStat idle: %v", err)
	}
	snapIdle, _ := c.Snapshot()
	dtIdle := idleTotal - baseTotal
	diIdle := idleIdle - baseIdle
	var idlePct float64
	if dtIdle > 0 && dtIdle >= diIdle {
		idlePct = float64(dtIdle-diIdle) * 100 / float64(dtIdle)
	}
	t.Logf("idle window (300ms): Collector.CPUUsage=%d%% (exact=%.2f%%, deltaTotal=%d, deltaIdle=%d)",
		snapIdle.CPUUsage, idlePct, dtIdle, diIdle)

	// Sample 3: burn CPU across all available cores for 400ms.
	var stop atomic.Bool
	var wg sync.WaitGroup
	workers := runtime.GOMAXPROCS(0)
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			x := uint64(1)
			for !stop.Load() {
				x = x*1664525 + 1013904223
			}
			_ = x
		}()
	}

	time.Sleep(400 * time.Millisecond)
	stop.Store(true)
	wg.Wait()

	busyTotal, busyIdle, err := readCPUProcStat(defaultProcStatPath)
	if err != nil {
		t.Fatalf("readCPUProcStat busy: %v", err)
	}
	snapBusy, _ := c.Snapshot()
	dtBusy := busyTotal - idleTotal
	diBusy := busyIdle - idleIdle
	var busyPct float64
	if dtBusy > 0 && dtBusy >= diBusy {
		busyPct = float64(dtBusy-diBusy) * 100 / float64(dtBusy)
	}
	t.Logf("load window (400ms, %d workers): Collector.CPUUsage=%d%% (exact=%.2f%%, deltaTotal=%d, deltaIdle=%d)",
		workers, snapBusy.CPUUsage, busyPct, dtBusy, diBusy)

	if snapBusy.CPUUsage == 0 {
		t.Fatalf("expected CPUUsage > 0 under %d-core load, got 0%% (deltaTotal=%d deltaIdle=%d)",
			workers, dtBusy, diBusy)
	}
}
