package output

import (
	"fmt"
	"strconv"
	"strings"

	k8sresource "k8s.io/apimachinery/pkg/api/resource"
)

const (
	kiBytes = 1024.0
	miBytes = 1024.0 * 1024.0
	giBytes = 1024.0 * 1024.0 * 1024.0
	tiBytes = 1024.0 * 1024.0 * 1024.0 * 1024.0
)

// ValidateCPUUnit validates the --cpu-unit flag value.
func ValidateCPUUnit(unit string) error {
	switch unit {
	case "", "raw", "auto", "milli", "core":
		return nil
	default:
		return fmt.Errorf("unsupported --cpu-unit value %q: must be one of raw, auto, milli, core", unit)
	}
}

// ValidateMemoryUnit validates the --memory-unit flag value.
func ValidateMemoryUnit(unit string) error {
	switch unit {
	case "", "raw", "auto", "Mi", "Gi", "bytes":
		return nil
	default:
		return fmt.Errorf("unsupported --memory-unit value %q: must be one of raw, auto, Mi, Gi, bytes", unit)
	}
}

// FormatCPU formats a CPU quantity according to unit (raw, auto, milli, core).
func FormatCPU(q k8sresource.Quantity, unit string) string {
	switch unit {
	case "", "raw":
		return q.String()
	case "milli":
		return fmt.Sprintf("%dm", q.MilliValue())
	case "core":
		return trimDecimal(float64(q.MilliValue()) / 1000.0)
	case "auto":
		milli := q.MilliValue()
		if milli != 0 && milli < 1000 && milli > -1000 {
			return fmt.Sprintf("%dm", milli)
		}
		return trimDecimal(float64(milli) / 1000.0)
	default:
		return q.String()
	}
}

// FormatMemory formats a memory quantity according to unit (raw, auto, Mi, Gi, bytes).
func FormatMemory(q k8sresource.Quantity, unit string) string {
	switch unit {
	case "", "raw":
		return q.String()
	case "bytes":
		return strconv.FormatInt(q.Value(), 10)
	case "Mi":
		return trimDecimal(q.AsApproximateFloat64()/miBytes) + "Mi"
	case "Gi":
		return trimDecimal(q.AsApproximateFloat64()/giBytes) + "Gi"
	case "auto":
		val := q.AsApproximateFloat64()
		switch {
		case val >= tiBytes:
			return trimDecimal(val/tiBytes) + "Ti"
		case val >= giBytes:
			return trimDecimal(val/giBytes) + "Gi"
		case val >= miBytes:
			return trimDecimal(val/miBytes) + "Mi"
		case val >= kiBytes:
			return trimDecimal(val/kiBytes) + "Ki"
		default:
			return strconv.FormatInt(q.Value(), 10)
		}
	default:
		return q.String()
	}
}

func trimDecimal(v float64) string {
	s := fmt.Sprintf("%.2f", v)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}
