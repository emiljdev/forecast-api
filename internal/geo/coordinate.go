package geo

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

const decimalPlaces = 4

var (
	decimalDegrees = regexp.MustCompile(`^[+-]?\d+(\.\d+)?$`)
	unitsPerDegree = math.Pow10(decimalPlaces)
)

type Coordinate int32

// ParseDegrees truncates decimal input within ±limit to four decimal places.
func ParseDegrees(value string, limit int) (float64, bool) {
	if !decimalDegrees.MatchString(value) {
		return 0, false
	}

	whole, fraction, _ := strings.Cut(value, ".")
	if len(fraction) > decimalPlaces {
		value = whole + "." + fraction[:decimalPlaces]
	}

	degrees, err := strconv.ParseFloat(value, 64)
	if err != nil || math.Abs(degrees) > float64(limit) {
		return 0, false
	}
	if math.Abs(degrees) == float64(limit) && strings.Trim(fraction, "0") != "" {
		return 0, false
	}

	return degrees, true
}

// Truncate converts valid degrees to a coordinate, rounding toward zero.
func Truncate(degrees float64) Coordinate {
	magnitude := math.Abs(degrees)
	units := math.Round(magnitude * unitsPerDegree)
	if units/unitsPerDegree > magnitude {
		units--
	}

	return Coordinate(math.Copysign(units, degrees))
}

// Degrees returns the coordinate in decimal degrees.
func (c Coordinate) Degrees() float64 {
	return float64(c) / unitsPerDegree
}

// String formats decimal degrees without unnecessary trailing zeros.
func (c Coordinate) String() string {
	return strconv.FormatFloat(c.Degrees(), 'f', -1, 64)
}
