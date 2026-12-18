package geo_test

import (
	"math"
	"testing"

	"github.com/emiljdev/forecast-api/internal/geo"
)

func TestDecimalCoordinatesTruncateTowardZero(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  string
	}{
		{"59.913999999999999", "59.9139"},
		{"-10.75009999999999999", "-10.75"},
		{"+10.0011", "10.0011"},
		{"-0.00009", "0"},
		{"180.00000", "180"},
	} {
		degrees, ok := geo.ParseDegrees(tc.input, 180)
		if !ok {
			t.Errorf("ParseDegrees rejected %q", tc.input)
			continue
		}
		if got := geo.Truncate(degrees).String(); got != tc.want {
			t.Errorf("coordinate for %q = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestTruncateNearDecimalBoundaries(t *testing.T) {
	for _, boundary := range []float64{10.0011, -10.0011} {
		degrees := math.Nextafter(boundary, 0)
		want := math.Copysign(10.001, boundary)
		if got := geo.Truncate(degrees).Degrees(); got != want {
			t.Errorf("Truncate(%v) = %v, want %v", degrees, got, want)
		}
	}
}
