package spec

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// memoryUnits maps suffixes to multipliers. Binary (Ki, Mi, Gi) and decimal (K, M, G)
// units follow the Kubernetes convention.
var memoryUnits = []struct {
	suffix string
	factor float64
}{
	// Two-letter suffixes first, so "Mi" is not parsed as "M" + "i".
	{"Ki", 1 << 10}, {"Mi", 1 << 20}, {"Gi", 1 << 30}, {"Ti", 1 << 40},
	{"K", 1e3}, {"M", 1e6}, {"G", 1e9}, {"T", 1e12},
}

// ParseMemory converts a quantity such as "256Mi", "1.5Gi" or "512M" into bytes.
// A plain number means bytes. An empty string returns 0 (no limit).
func ParseMemory(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	num, factor := s, 1.0
	for _, u := range memoryUnits {
		if strings.HasSuffix(s, u.suffix) {
			num, factor = strings.TrimSuffix(s, u.suffix), u.factor
			break
		}
	}
	v, err := strconv.ParseFloat(num, 64)
	if err != nil || v < 0 || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, fmt.Errorf("invalid quantity %q (examples: 256Mi, 1Gi, 512M)", s)
	}
	b := v * factor
	if b > math.MaxInt64 {
		return 0, fmt.Errorf("quantity %q is too large", s)
	}
	return int64(b), nil
}
