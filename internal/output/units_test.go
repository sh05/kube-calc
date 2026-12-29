package output

import (
	"testing"

	k8sresource "k8s.io/apimachinery/pkg/api/resource"
)

func TestValidateUnits(t *testing.T) {
	for _, u := range []string{"", "raw", "auto", "milli", "core"} {
		if err := ValidateCPUUnit(u); err != nil {
			t.Errorf("ValidateCPUUnit(%q) unexpected error: %v", u, err)
		}
	}
	if err := ValidateCPUUnit("ghz"); err == nil {
		t.Error("expected error for invalid cpu unit")
	}

	for _, u := range []string{"", "raw", "auto", "Mi", "Gi", "bytes"} {
		if err := ValidateMemoryUnit(u); err != nil {
			t.Errorf("ValidateMemoryUnit(%q) unexpected error: %v", u, err)
		}
	}
	if err := ValidateMemoryUnit("MB"); err == nil {
		t.Error("expected error for invalid memory unit")
	}
}

func TestFormatCPU(t *testing.T) {
	tests := []struct {
		qty  string
		unit string
		want string
	}{
		{"250m", "raw", "250m"},
		{"2000m", "raw", "2"},
		{"250m", "auto", "250m"},
		{"2000m", "auto", "2"},
		{"5400m", "auto", "5.4"},
		{"0", "auto", "0"},
		{"250m", "milli", "250m"},
		{"2", "milli", "2000m"},
		{"5400m", "milli", "5400m"},
		{"250m", "core", "0.25"},
		{"2", "core", "2"},
		{"5400m", "core", "5.4"},
	}

	for _, tc := range tests {
		got := FormatCPU(k8sresource.MustParse(tc.qty), tc.unit)
		if got != tc.want {
			t.Errorf("FormatCPU(%s, %s) = %q, want %q", tc.qty, tc.unit, got, tc.want)
		}
	}
}

func TestFormatMemory(t *testing.T) {
	tests := []struct {
		qty  string
		unit string
		want string
	}{
		{"128Mi", "raw", "128Mi"},
		{"7080Mi", "auto", "6.91Gi"},
		{"4Gi", "auto", "4Gi"},
		{"128Mi", "auto", "128Mi"},
		{"512Ki", "auto", "512Ki"},
		{"0", "auto", "0"},
		{"128Mi", "Mi", "128Mi"},
		{"4Gi", "Mi", "4096Mi"},
		{"128Mi", "Gi", "0.12Gi"},
		{"4Gi", "Gi", "4Gi"},
		{"7080Mi", "Gi", "6.91Gi"},
		{"128Mi", "bytes", "134217728"},
	}

	for _, tc := range tests {
		got := FormatMemory(k8sresource.MustParse(tc.qty), tc.unit)
		if got != tc.want {
			t.Errorf("FormatMemory(%s, %s) = %q, want %q", tc.qty, tc.unit, got, tc.want)
		}
	}
}
