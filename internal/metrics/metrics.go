package metrics

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	// HWmon default path
	HWMonDefaultPath = "/sys/class/hwmon/hwmon*"
)

type CPUStats struct {
	Total uint64
	Idle  uint64
}

// Snapshot will store the values needed to display in the LCD
type Snapshot struct {
	CPUTempC int
	GPUTempC int
	CPUUsage int
}

// Read the file at the path and return an int
func readIntFile(path string) (int64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
}

// Find HWMon directories
func findHWMonByNames(names ...string) (string, error) {
	matches, err := filepath.Glob(HWMonDefaultPath)
	if err != nil {
		return "", err
	}

	for _, dir := range matches {
		raw, err := os.ReadFile(filepath.Join(dir, "name"))
		if err != nil {
			continue
		}
		hwName := strings.TrimSpace(string(raw))
		for _, target := range names {
			if hwName == target {
				return dir, nil
			}
		}
	}
	return "", fmt.Errorf("no hwmon found for %v", names)
}
