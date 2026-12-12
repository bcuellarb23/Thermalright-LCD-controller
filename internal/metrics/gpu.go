package metrics

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/NVIDIA/go-nvml/pkg/nvml"
)

// This file is in charge of reading and populate all the metrics reade from the GPU:
// GPU Temp
// GPU usage
// GPU frequency
// GPU power

// gpuTempReader truct will store gpu states for the reading
type gpuTempReader struct {
	useNVML   bool
	nvmlDev   nvml.Device
	sysfsPath string
}

// Read GPU temperature in Celcius
// create a new gpu reader checking if the user uses nvidia propieatary
func newGPUTempReader(gpuIndex int) (*gpuTempReader, error) {
	if ret := nvml.Init(); ret == nvml.SUCCESS {
		dev, devRet := nvml.DeviceGetHandleByIndex(gpuIndex)
		if devRet == nvml.SUCCESS {
			if _, tempRet := dev.GetTemperature(nvml.TEMPERATURE_GPU); tempRet == nvml.SUCCESS {
				return &gpuTempReader{useNVML: true, nvmlDev: dev}, nil
			}
		}
		_ = nvml.Shutdown()
	}

	sysfsPath, err := findGPUHwmonTemp()
	if err != nil {
		return nil, fmt.Errorf("no NVML or sysfs GPU temp sensor found: %w", err)
	}
	return &gpuTempReader{useNVML: false, sysfsPath: sysfsPath}, nil
}

func (r *gpuTempReader) ReadGPUTempC() (int, error) {
	if r.useNVML {
		temp, ret := r.nvmlDev.GetTemperature(nvml.TEMPERATURE_GPU)
		if ret != nvml.SUCCESS {
			return 0, fmt.Errorf("nvml GetTemperature: %s", nvml.ErrorString(ret))
		}
		return int(temp), nil
	}

	data, err := os.ReadFile(r.sysfsPath)
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", r.sysfsPath, err)
	}

	milliC, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse temp from %s: %w", r.sysfsPath, err)
	}

	return int(milliC) / 1000.0, nil
}

func (r *gpuTempReader) Close() error {
	if r.useNVML {
		if ret := nvml.Shutdown(); ret != nvml.SUCCESS {
			return fmt.Errorf("nvml Shutdown: %s", nvml.ErrorString(ret))
		}
	}
	return nil
}

func findGPUHwmonTemp() (string, error) {
	patterns := []string{
		"/sys/class/drm/card*/device/hwmon/hwmon*",
		"/sys/class/hwmon/hwmon*",
	}
	gpuDrivers := map[string]bool{
		"nouveau": true,
		"amdgpu":  true,
		"xe":      true,
		"i915":    true,
	}

	for _, pat := range patterns {
		dirs, err := filepath.Glob(pat)
		if err != nil {
			continue
		}
		for _, dir := range dirs {
			nameBytes, err := os.ReadFile(filepath.Join(dir, "name"))
			if err != nil {
				continue
			}
			driver := strings.TrimSpace(string(nameBytes))
			if !gpuDrivers[driver] {
				continue
			}
			inputs, err := filepath.Glob(filepath.Join(dir, "temp*_input"))
			if err == nil && len(inputs) > 0 {
				return inputs[0], nil
			}
		}
	}

	return "", fmt.Errorf("no matching hwmon temp*_input found")
}
