package metrics

import "testing"

func TestFindProcUsage(t *testing.T) {
	total, idle, err := findCPUProcUsage()
	if err != nil {
		t.Fatalf("error: %v", err)
	}

	t.Logf("total: %v, idle: %v", total, idle)
}
