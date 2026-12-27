package metrics

import (
	"errors"
	"fmt"

	"github.com/NVIDIA/go-nvml/pkg/nvml"
)

var gpuHWMonDrivers = []string{"nouveau", "amdgpu", "xe", "i915"}

type gpuReader struct {
	useNVML   bool
	nvmlDev   nvml.Device
	sysfsPath string
}

func newGPUReader(gpuIndex int, hwmonGlobs []string) *gpuReader {
	if ret := nvml.Init(); ret == nvml.SUCCESS {
		dev, devRet := nvml.DeviceGetHandleByIndex(gpuIndex)
		if devRet == nvml.SUCCESS {
			if _, tempRet := dev.GetTemperature(nvml.TEMPERATURE_GPU); tempRet == nvml.SUCCESS {
				return &gpuReader{useNVML: true, nvmlDev: dev}
			}
		}
		_ = nvml.Shutdown()
	}

	return newSysfsGPUReader(hwmonGlobs)
}

func newSysfsGPUReader(hwmonGlobs []string) *gpuReader {
	sysfsPath, err := findHWMonFile(hwmonGlobs, gpuHWMonDrivers, "temp*_input")
	if err != nil {
		return nil
	}
	return &gpuReader{sysfsPath: sysfsPath}
}

func (r *gpuReader) snapshot() (deviceMetrics, error) {
	if r == nil {
		return deviceMetrics{}, nil
	}

	var m deviceMetrics
	var errs []error

	tempC, err := r.readTempC()
	if err != nil {
		errs = append(errs, fmt.Errorf("gpu temp: %w", err))
	} else {
		m.tempC = tempC
	}

	if r.useNVML {
		if usage, err := r.readUsage(); err != nil {
			errs = append(errs, fmt.Errorf("gpu usage: %w", err))
		} else {
			m.usage = usage
		}

		if freqMHz, err := r.readFreqMHz(); err != nil {
			errs = append(errs, fmt.Errorf("gpu freq: %w", err))
		} else {
			m.freqMHz = freqMHz
		}

		if powerW, err := r.readPowerW(); err != nil {
			errs = append(errs, fmt.Errorf("gpu power: %w", err))
		} else {
			m.powerW = powerW
		}
	}

	return m, errors.Join(errs...)
}

func (r *gpuReader) readTempC() (uint32, error) {
	if r.useNVML {
		temp, ret := r.nvmlDev.GetTemperature(nvml.TEMPERATURE_GPU)
		if ret != nvml.SUCCESS {
			return 0, nvmlError("get temperature", ret)
		}
		return temp, nil
	}

	if r.sysfsPath == "" {
		return 0, nil
	}
	return readMilliTempC(r.sysfsPath)
}

func (r *gpuReader) readUsage() (uint32, error) {
	if !r.useNVML {
		return 0, nil
	}
	util, ret := r.nvmlDev.GetUtilizationRates()
	if ret != nvml.SUCCESS {
		return 0, nvmlError("get utilization rates", ret)
	}
	return util.Gpu, nil
}

func (r *gpuReader) readFreqMHz() (uint32, error) {
	if !r.useNVML {
		return 0, nil
	}
	freq, ret := r.nvmlDev.GetClockInfo(nvml.CLOCK_GRAPHICS)
	if ret != nvml.SUCCESS {
		return 0, nvmlError("get clock info", ret)
	}
	return freq, nil
}

func (r *gpuReader) readPowerW() (uint32, error) {
	if !r.useNVML {
		return 0, nil
	}
	mw, ret := r.nvmlDev.GetPowerUsage()
	if ret != nvml.SUCCESS {
		return 0, nvmlError("get power usage", ret)
	}
	return (mw + 500) / 1000, nil
}

func (r *gpuReader) close() error {
	if r == nil || !r.useNVML {
		return nil
	}
	r.useNVML = false
	r.nvmlDev = nil
	if ret := nvml.Shutdown(); ret != nvml.SUCCESS {
		return nvmlError("shutdown", ret)
	}
	return nil
}

func nvmlError(op string, ret nvml.Return) error {
	return fmt.Errorf("nvml %s: %s", op, nvml.ErrorString(ret))
}
