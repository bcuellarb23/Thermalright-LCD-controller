package metrics

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultHWMonGlob       = "/sys/class/hwmon/hwmon*"
	defaultDRMHWMonGlob    = "/sys/class/drm/card*/device/hwmon/hwmon*"
	defaultThermalZoneGlob = "/sys/class/thermal/thermal_zone*/temp"
	defaultProcStatPath    = "/proc/stat"
	defaultCPUFreqPath     = "/sys/devices/system/cpu/cpufreq/policy0/scaling_cur_freq"
	defaultRAPLGlob        = "/sys/class/powercap/intel-rapl*"
)

// Snapshot holds a point-in-time reading of CPU and GPU metrics for the LCD.
type Snapshot struct {
	CPUTempC uint32
	CPUUsage uint32
	CPUFreq  uint32
	CPUPower uint32

	GPUTempC uint32
	GPUUsage uint32
	GPUFreq  uint32
	GPUPower uint32
}

// deviceMetrics is the shared internal reading returned by both CPU and GPU readers.
type deviceMetrics struct {
	tempC   uint32
	usage   uint32
	freqMHz uint32
	powerW  uint32
}

type collectorConfig struct {
	gpuIndex        int
	hwmonGlob       string
	drmHWMonGlob    string
	thermalZoneGlob string
	procStatPath    string
	cpuFreqPath     string
	raplGlob        string
	now             func() time.Time
	disableNVML     bool
}

func defaultCollectorConfig() collectorConfig {
	return collectorConfig{
		gpuIndex:        0,
		hwmonGlob:       defaultHWMonGlob,
		drmHWMonGlob:    defaultDRMHWMonGlob,
		thermalZoneGlob: defaultThermalZoneGlob,
		procStatPath:    defaultProcStatPath,
		cpuFreqPath:     defaultCPUFreqPath,
		raplGlob:        defaultRAPLGlob,
		now:             time.Now,
	}
}

// Option configures a Collector.
type Option func(*collectorConfig)

// WithGPUIndex selects which GPU index NVML queries (defaults to 0).
func WithGPUIndex(index int) Option {
	return func(cfg *collectorConfig) {
		cfg.gpuIndex = index
	}
}

// Collector discovers available telemetry sensors once and collects Snapshots on demand.
// It is safe for concurrent use by multiple goroutines.
type Collector struct {
	mu  sync.Mutex
	cpu *cpuReader
	gpu *gpuReader
}

// NewCollector initializes CPU and GPU telemetry readers. Missing optional sensors
// degrade gracefully to zero values rather than failing construction.
func NewCollector(opts ...Option) *Collector {
	cfg := defaultCollectorConfig()
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return newCollectorWithConfig(cfg)
}

func newCollectorWithConfig(cfg collectorConfig) *Collector {
	var gpu *gpuReader
	globs := []string{cfg.drmHWMonGlob, cfg.hwmonGlob}
	if cfg.disableNVML {
		gpu = newSysfsGPUReader(globs)
	} else {
		gpu = newGPUReader(cfg.gpuIndex, globs)
	}

	return &Collector{
		cpu: newCPUReader(cfg),
		gpu: gpu,
	}
}

// Snapshot reads all available CPU and GPU sensors in a best-effort pass.
// Any sensor read errors are combined with errors.Join so callers can log them
// while still rendering the remaining valid metrics.
func (c *Collector) Snapshot() (Snapshot, error) {
	if c == nil {
		return Snapshot{}, nil
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	var snap Snapshot
	var errs []error

	if c.cpu != nil {
		cpuSnap, err := c.cpu.snapshot()
		snap.CPUTempC = cpuSnap.tempC
		snap.CPUUsage = cpuSnap.usage
		snap.CPUFreq = cpuSnap.freqMHz
		snap.CPUPower = cpuSnap.powerW
		if err != nil {
			errs = append(errs, err)
		}
	}

	if c.gpu != nil {
		gpuSnap, err := c.gpu.snapshot()
		snap.GPUTempC = gpuSnap.tempC
		snap.GPUUsage = gpuSnap.usage
		snap.GPUFreq = gpuSnap.freqMHz
		snap.GPUPower = gpuSnap.powerW
		if err != nil {
			errs = append(errs, err)
		}
	}

	return snap, errors.Join(errs...)
}

// Close releases underlying telemetry resources (such as NVML). It is safe to call multiple times.
func (c *Collector) Close() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gpu == nil {
		return nil
	}
	return c.gpu.close()
}

func readTrimmedFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

func readUintFile(path string) (uint64, error) {
	raw, err := readTrimmedFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(raw, 10, 64)
}

func readMilliTempC(path string) (uint32, error) {
	raw, err := readTrimmedFile(path)
	if err != nil {
		return 0, err
	}
	milliC, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, err
	}
	if milliC <= 0 {
		return 0, nil
	}
	return clampUint32(uint64(milliC / 1000)), nil
}

func clampUint32(v uint64) uint32 {
	if v > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(v)
}

// findHWMonFile searches hwmon directories matching any pattern in globs whose
// "name" file matches one of drivers, returning the first file matching filePattern.
func findHWMonFile(globs []string, drivers []string, filePattern string) (string, error) {
	for _, glob := range globs {
		if glob == "" {
			continue
		}
		dirs, err := filepath.Glob(glob)
		if err != nil {
			continue
		}
		for _, dir := range dirs {
			hwName, err := readTrimmedFile(filepath.Join(dir, "name"))
			if err != nil || !slices.Contains(drivers, hwName) {
				continue
			}
			matches, err := filepath.Glob(filepath.Join(dir, filePattern))
			if err == nil && len(matches) > 0 {
				return matches[0], nil
			}
		}
	}
	return "", fmt.Errorf("no hwmon %s found for %v", filePattern, drivers)
}
