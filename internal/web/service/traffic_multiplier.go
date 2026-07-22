package service

import (
	"fmt"
	"math"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
)

func normalizeTrafficMultiplier(multiplier float64) float64 {
	if multiplier <= 0 || math.IsNaN(multiplier) || math.IsInf(multiplier, 0) {
		return 1
	}
	return multiplier
}

func scaleTraffic(value int64, multiplier float64) int64 {
	if value <= 0 {
		return 0
	}
	scaled := float64(value) * normalizeTrafficMultiplier(multiplier)
	if math.IsInf(scaled, 0) || scaled >= float64(database.TrafficMax) {
		return database.TrafficMax
	}
	return int64(math.Round(scaled))
}

// clampedTrafficAddExpr performs the addition only when it cannot overflow.
// Traffic counters are non-negative, so saturation at TrafficMax is sufficient.
func clampedTrafficAddExpr(column string) string {
	return fmt.Sprintf(
		"CASE WHEN %s > %d - ? THEN %d ELSE %s + ? END",
		column,
		database.TrafficMax,
		database.TrafficMax,
		column,
	)
}
