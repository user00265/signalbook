// Package geo provides Maidenhead grid conversions, great-circle distance
// calculations, and GeoJSON polygon point-in-polygon lookups.
package geo

import (
	"math"
	"strings"
)

const earthRadiusKm = 6371.0

// GridToLatLon converts a 4- or 6-character Maidenhead grid locator to the
// latitude and longitude (in degrees) of the center of that grid square.
func GridToLatLon(grid string) (lat, lon float64, ok bool) {
	g := strings.ToUpper(strings.TrimSpace(grid))
	if len(g) != 4 && len(g) != 6 {
		return 0, 0, false
	}

	if g[0] < 'A' || g[0] > 'R' || g[1] < 'A' || g[1] > 'R' {
		return 0, 0, false
	}
	if g[2] < '0' || g[2] > '9' || g[3] < '0' || g[3] > '9' {
		return 0, 0, false
	}

	lon = float64(g[0]-'A')*20.0 - 180.0 + float64(g[2]-'0')*2.0
	lat = float64(g[1]-'A')*10.0 - 90.0 + float64(g[3]-'0')*1.0

	if len(g) == 4 {
		lon += 1.0
		lat += 0.5
		return lat, lon, true
	}

	if g[4] < 'A' || g[4] > 'X' || g[5] < 'A' || g[5] > 'X' {
		return 0, 0, false
	}

	lon += float64(g[4]-'A')*(2.0/24.0) + (1.0 / 24.0)
	lat += float64(g[5]-'A')*(1.0/24.0) + (1.0 / 48.0)
	return lat, lon, true
}

// DistanceKm computes the great-circle distance in kilometers between two
// 4- or 6-character Maidenhead grid locators using the haversine formula.
func DistanceKm(gridA, gridB string) (int, bool) {
	lat1, lon1, ok := GridToLatLon(gridA)
	if !ok {
		return 0, false
	}
	lat2, lon2, ok := GridToLatLon(gridB)
	if !ok {
		return 0, false
	}

	rad := math.Pi / 180.0
	phi1 := lat1 * rad
	phi2 := lat2 * rad
	dPhi := (lat2 - lat1) * rad
	dLambda := (lon2 - lon1) * rad

	sinHalfPhi := math.Sin(dPhi / 2.0)
	sinHalfLambda := math.Sin(dLambda / 2.0)

	a := sinHalfPhi*sinHalfPhi + math.Cos(phi1)*math.Cos(phi2)*sinHalfLambda*sinHalfLambda
	if a > 1.0 {
		a = 1.0
	}
	c := 2.0 * math.Atan2(math.Sqrt(a), math.Sqrt(1.0-a))

	return int(math.Round(earthRadiusKm * c)), true
}
