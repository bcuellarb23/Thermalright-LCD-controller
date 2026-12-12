package metrics

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// This File is in charge to read and populate all the matrict taken from the CPU readings:
// CPU Temp
// CPU usage
// CPU frequency
// CPU power

// Read CPU temperature in Celcius This function returns CPU Temp field and must be called in metrics
func ReadCPUTempC() (uint64, error) {
	if dir, err := findHWMonByNames("coretemp", "k10temp", "zenpower"); err == nil {
		inputs, _ := filepath.Glob(filepath.Join(dir, "temp*_input"))
		if len(inputs) > 0 {
			milliC, err := readIntFile(inputs[0])
			if err == nil {
				return uint64(milliC / 1000), nil
			}
		}
	}
	zones, err := filepath.Glob("/sys/class/thermal/thermal_zone*/temp")
	if err != nil || len(zones) == 0 {
		return 0, fmt.Errorf("no CPU temperature source available")
	}

	milliC, err := readIntFile(zones[0])
	if err != nil {
		return 0, err
	}
	return uint64(milliC / 1000), nil
}

// CPU Usage in %
// CPUUsageTracker is an struct that will have states for the usage calculation
type CPUUsageTracker struct {
	prevTotal uint64
	prevIdle  uint64
	hasPrev   bool
}

// Read CPU Usage returns a uint64 needed for the snapshot in metrics
func (t *CPUUsageTracker) ReadCPUUsage() uint64 {
	total, idle, err := findCPUProcUsage()

	if !t.hasPrev {
		t.prevTotal = total
		t.prevIdle = idle
		t.hasPrev = true
	}

	if err != nil {
		fmt.Errorf("error finding CPU proc: %w", err)
	}

	deltaTotal := total - t.prevTotal
	deltaIdle := idle - t.prevIdle
	t.prevTotal = total
	t.prevIdle = idle

	if deltaTotal == 0 {
		return 0
	}

	busy := (deltaTotal - deltaIdle) * 100 / uint64(deltaTotal)
	return busy
}

// Reader look for the values in /proc/stat, parses the total and idle contained in the first line
// The first line contains 8 fields to be used in the calculation, field 4th and 5th will be used for idle
func findCPUProcUsage() (uint64, uint64, error) {
	usageBytes, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, fmt.Errorf("read file: %w", err)
	}

	firstLine := usageBytes
	if newLineIdx := bytes.IndexByte(usageBytes, '\n'); newLineIdx != -1 {
		firstLine = usageBytes[:newLineIdx]
	}

	fields := strings.Fields(string(firstLine))
	if len(fields) < 9 || fields[0] != "cpu" {
		return 0, 0, fmt.Errorf("unexpected /proc/stat cpu line: %q", fields[0])
	}

	var total, idle uint64
	for i := 1; i < 9; i++ {
		val, err := strconv.ParseUint(fields[i], 10, 64)
		if err != nil {
			return 0, 0, fmt.Errorf("parse field %d (%q): %w,", i, fields, err)
		}
		total += val
		if i == 4 || i == 5 {
			idle += val
		}

	}
	return total, idle, nil
}

// CPU Frequency reader goes here
func readCPUFreq() (uint64, error) {
	freqBytes, err := os.ReadFile("/sys/devices/system/cpu/cpufreq/policy0/scaling_cur_freq")
	if err != nil {
		return 0, fmt.Errorf("error reading freq: %w", err)
	}

	freq, err := strconv.ParseUint(string(bytes.TrimSpace(freqBytes)), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse uint error: %w", err)
	}

	return freq / 1000, nil
}

// CPUPowerReader has logic and data to populate the energy consumption var for the snapshot
type CPUPowerReader struct {
	energyPath string
	maxPath    string
	prevEnergy uint64
	prevTime   time.Time
	hasPrev    bool
}

func NewCPUPowerReader() *CPUPowerReader {
	path := findRAPLPackageEnergyPath()
	maxPath := ""
	if path != "" {
		candidate := filepath.Join(filepath.Dir(path), "max_energy_range_uj")
		if _, err := os.Stat(candidate); err == nil {
			maxPath = candidate
		}
	}
	return &CPUPowerReader{
		energyPath: path,
		maxPath:    maxPath,
	}
}

func findRAPLPackageEnergyPath() string {
	matches, err := filepath.Glob("/sys/class/powercap/intel-rapl*")
	if err != nil {
		return ""
	}

	var fallback string
	for _, dir := range matches {
		energyFile := filepath.Join(dir, "energy_uj")
		if _, err := os.Stat(energyFile); err != nil {
			continue
		}
		if fallback == "" {
			fallback = energyFile
		}

		nameBytes, err := os.ReadFile(filepath.Join(dir, "name"))
		if err == nil && strings.TrimSpace(string(nameBytes)) == "package-0" {
			return energyFile
		}
	}
	return fallback
}

func (r *CPUPowerReader) ReadWatts() (uint64, bool, error) {
	if r.energyPath == "" {
		return 0, false, nil
	}

	now := time.Now()
	currEnergy, err := readIntFile(r.energyPath)
	if err != nil {
		if os.IsPermission(err) || os.IsNotExist(err) {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("read RAPL energy: %w", err)
	}

	if !r.hasPrev {
		r.prevEnergy = currEnergy
		r.prevTime = now
		r.hasPrev = true
		return 0, false, nil
	}

	elapsed := now.Sub(r.prevTime)
	r.prevTime = now

	var deltaUJ uint64
	if currEnergy >= r.prevEnergy {
		deltaUJ = currEnergy - r.prevEnergy
	} else if r.maxPath != "" {
		maxUJ, maxErr := readIntFile(r.maxPath)
		if maxErr != nil {
			r.prevEnergy = currEnergy
			return 0, false, fmt.Errorf("read max_energy_range_uj after wrap: %w", maxErr)
		}
		deltaUJ = (maxUJ - r.prevEnergy) + currEnergy
	}
	r.prevEnergy = currEnergy

	if elapsed <= 0 {
		return 0, false, nil
	}

	// Microjoules divided by microseconds equals watts.
	watts := float64(deltaUJ) / float64(elapsed.Microseconds())
	return uint64(watts), true, nil
}
