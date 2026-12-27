package metrics

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var cpuHWMonDrivers = []string{"coretemp", "k10temp", "zenpower"}

type cpuReader struct {
	tempPath string
	freqPath string
	usage    *cpuUsageReader
	power    *cpuPowerReader
}

func newCPUReader(cfg collectorConfig) *cpuReader {
	freqPath := ""
	if cfg.cpuFreqPath != "" {
		if _, err := os.Stat(cfg.cpuFreqPath); err == nil {
			freqPath = cfg.cpuFreqPath
		}
	}

	return &cpuReader{
		tempPath: findCPUTempPath(cfg.hwmonGlob, cfg.thermalZoneGlob),
		freqPath: freqPath,
		usage:    &cpuUsageReader{statPath: cfg.procStatPath},
		power:    newCPUPowerReader(cfg.raplGlob, cfg.now),
	}
}

func findCPUTempPath(hwmonGlob, thermalZoneGlob string) string {
	if path, err := findHWMonFile([]string{hwmonGlob}, cpuHWMonDrivers, "temp*_input"); err == nil {
		return path
	}
	if thermalZoneGlob == "" {
		return ""
	}
	zones, err := filepath.Glob(thermalZoneGlob)
	if err != nil || len(zones) == 0 {
		return ""
	}
	return zones[0]
}

func (r *cpuReader) snapshot() (deviceMetrics, error) {
	var m deviceMetrics
	var errs []error

	if r.tempPath != "" {
		tempC, err := r.readTempC()
		if err != nil {
			errs = append(errs, fmt.Errorf("cpu temp: %w", err))
		} else {
			m.tempC = tempC
		}
	}

	if r.usage != nil {
		usage, err := r.usage.read()
		if err != nil {
			errs = append(errs, fmt.Errorf("cpu usage: %w", err))
		} else {
			m.usage = usage
		}
	}

	if r.freqPath != "" {
		freqMHz, err := r.readFreqMHz()
		if err != nil {
			errs = append(errs, fmt.Errorf("cpu freq: %w", err))
		} else {
			m.freqMHz = freqMHz
		}
	}

	if r.power != nil {
		powerW, err := r.power.read()
		if err != nil {
			errs = append(errs, fmt.Errorf("cpu power: %w", err))
		} else {
			m.powerW = powerW
		}
	}

	return m, errors.Join(errs...)
}

func (r *cpuReader) readTempC() (uint32, error) {
	return readMilliTempC(r.tempPath)
}

func (r *cpuReader) readFreqMHz() (uint32, error) {
	freqKHz, err := readUintFile(r.freqPath)
	if err != nil {
		return 0, err
	}
	return clampUint32(freqKHz / 1000), nil
}

type cpuUsageReader struct {
	statPath    string
	prevTotal   uint64
	prevIdle    uint64
	initialized bool
}

func (r *cpuUsageReader) read() (uint32, error) {
	total, idle, err := readCPUProcStat(r.statPath)
	if err != nil {
		return 0, err
	}

	if !r.initialized {
		r.prevTotal = total
		r.prevIdle = idle
		r.initialized = true
		return 0, nil
	}

	prevTotal := r.prevTotal
	prevIdle := r.prevIdle
	r.prevTotal = total
	r.prevIdle = idle

	if total <= prevTotal {
		return 0, nil
	}

	deltaTotal := total - prevTotal
	var deltaIdle uint64
	if idle > prevIdle {
		deltaIdle = idle - prevIdle
	}
	if deltaIdle >= deltaTotal {
		return 0, nil
	}

	busy := math.Round(float64(deltaTotal-deltaIdle) * 100 / float64(deltaTotal))
	return clampUint32(uint64(busy)), nil
}

// readCPUProcStat parses aggregate CPU total and idle jiffies from the first line of /proc/stat.
// It sums fields 1..8 (user, nice, system, idle, iowait, irq, softirq, steal) and treats
// idle (field 4) + iowait (field 5) as idle time.
func readCPUProcStat(path string) (uint64, uint64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, fmt.Errorf("read %s: %w", path, err)
	}

	firstLine := data
	if nl := bytes.IndexByte(data, '\n'); nl != -1 {
		firstLine = data[:nl]
	}

	fields := strings.Fields(string(firstLine))
	if len(fields) < 9 || fields[0] != "cpu" {
		return 0, 0, fmt.Errorf("unexpected %s cpu line: %q", path, strings.TrimSpace(string(firstLine)))
	}

	var total, idle uint64
	for i := 1; i < 9; i++ {
		val, err := strconv.ParseUint(fields[i], 10, 64)
		if err != nil {
			return 0, 0, fmt.Errorf("parse %s field %d (%q): %w", path, i, fields[i], err)
		}
		total += val
		if i == 4 || i == 5 {
			idle += val
		}
	}

	return total, idle, nil
}

type cpuPowerReader struct {
	energyPath string
	maxPath    string
	prevEnergy uint64
	prevTime   time.Time
	now        func() time.Time
}

func newCPUPowerReader(raplGlob string, now func() time.Time) *cpuPowerReader {
	energyPath := findRAPLPackageEnergyPath(raplGlob)
	if energyPath == "" {
		return nil
	}

	maxPath := ""
	candidate := filepath.Join(filepath.Dir(energyPath), "max_energy_range_uj")
	if _, err := os.Stat(candidate); err == nil {
		maxPath = candidate
	}

	if now == nil {
		now = time.Now
	}

	return &cpuPowerReader{
		energyPath: energyPath,
		maxPath:    maxPath,
		now:        now,
	}
}

func findRAPLPackageEnergyPath(raplGlob string) string {
	if raplGlob == "" {
		return ""
	}
	matches, err := filepath.Glob(raplGlob)
	if err != nil {
		return ""
	}

	var fallback string
	for _, dir := range matches {
		energyFile := filepath.Join(dir, "energy_uj")
		f, err := os.Open(energyFile)
		if err != nil {
			continue
		}
		_ = f.Close()

		if fallback == "" {
			fallback = energyFile
		}

		name, err := readTrimmedFile(filepath.Join(dir, "name"))
		if err == nil && name == "package-0" {
			return energyFile
		}
	}
	return fallback
}

func (r *cpuPowerReader) read() (uint32, error) {
	if r == nil || r.energyPath == "" {
		return 0, nil
	}

	now := r.now()
	currEnergy, err := readUintFile(r.energyPath)
	if err != nil {
		return 0, err
	}

	if r.prevTime.IsZero() {
		r.prevEnergy = currEnergy
		r.prevTime = now
		return 0, nil
	}

	elapsedUS := now.Sub(r.prevTime).Microseconds()
	prevEnergy := r.prevEnergy
	r.prevTime = now
	r.prevEnergy = currEnergy

	if elapsedUS <= 0 {
		return 0, nil
	}

	var deltaUJ uint64
	if currEnergy >= prevEnergy {
		deltaUJ = currEnergy - prevEnergy
	} else if r.maxPath != "" {
		maxUJ, err := readUintFile(r.maxPath)
		if err != nil {
			return 0, fmt.Errorf("read max_energy_range_uj: %w", err)
		}
		if maxUJ < prevEnergy {
			return 0, nil
		}
		deltaUJ = (maxUJ - prevEnergy) + currEnergy
	} else {
		return 0, nil
	}

	// Microjoules divided by microseconds equals watts.
	return clampUint32(deltaUJ / uint64(elapsedUS)), nil
}
