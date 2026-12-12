package metrics

import (
	"testing"
)

func TestReadCPUTempC(t *testing.T) {
	tempC, err := ReadCPUTempC()
	if err != nil {
		t.Errorf("Could not get the temperature error: %v", err)
	}

	t.Logf("the temperature of the cpu is:  %v", tempC)
}

func TestReadGPUTempC(t *testing.T) {
	reader, err := newGPUTempReader(0)
	if err != nil {
		t.Fatalf("newGPUTempReader(0): %v", err)
	}
	defer func() {
		if closeErr := reader.Close(); closeErr != nil {
			t.Errorf("reader.Close(): %v", closeErr)
		}
	}()

	tempC, err := reader.ReadGPUTempC()
	if err != nil {
		t.Fatalf("reader.TempC(): %v", err)
	}

	if tempC <= 0 || tempC > 120 {
		t.Errorf("unexpected GPU temperature: %v", tempC)
	}

	t.Logf("GPU temperature: %v", tempC)
}
