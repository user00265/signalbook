package radio

import (
	"encoding/json"
	"errors"
	"fmt"
)

// GeoPolygon represents a single GeoJSON polygon with an outer ring, optional
// inner hole rings, and a precomputed [minLon, minLat, maxLon, maxLat] bounding box.
type GeoPolygon struct {
	Outer [][2]float64
	Holes [][][2]float64
	BBox  [4]float64
}

// GeoFeature represents a parsed GeoJSON Feature with its properties and polygons.
type GeoFeature struct {
	Props    map[string]any
	Polygons []GeoPolygon
}

type geoFeatureCollection struct {
	Type     string          `json:"type"`
	Features []geoRawFeature `json:"features"`
}

type geoRawFeature struct {
	Type       string         `json:"type"`
	Properties map[string]any `json:"properties"`
	Geometry   *geoGeometry   `json:"geometry"`
}

type geoGeometry struct {
	Type        string          `json:"type"`
	Coordinates json.RawMessage `json:"coordinates"`
}

// ParseGeoJSON parses a GeoJSON FeatureCollection containing Polygon and/or
// MultiPolygon geometries into GeoFeature slices with precomputed bounding boxes.
func ParseGeoJSON(raw []byte) ([]GeoFeature, error) {
	if len(raw) == 0 {
		return nil, errors.New("radio: empty GeoJSON payload")
	}

	var fc geoFeatureCollection
	if err := json.Unmarshal(raw, &fc); err != nil {
		return nil, fmt.Errorf("radio: decode GeoJSON feature collection: %w", err)
	}
	if fc.Type != "FeatureCollection" {
		return nil, fmt.Errorf("radio: unsupported GeoJSON type %q", fc.Type)
	}

	features := make([]GeoFeature, 0, len(fc.Features))
	for _, f := range fc.Features {
		if f.Geometry == nil {
			continue
		}

		var polys []GeoPolygon
		switch f.Geometry.Type {
		case "Polygon":
			var rings [][][]float64
			if err := json.Unmarshal(f.Geometry.Coordinates, &rings); err != nil {
				return nil, fmt.Errorf("radio: decode Polygon coordinates: %w", err)
			}
			if poly, ok := buildGeoPolygon(rings); ok {
				polys = append(polys, poly)
			}
		case "MultiPolygon":
			var multi [][][][]float64
			if err := json.Unmarshal(f.Geometry.Coordinates, &multi); err != nil {
				return nil, fmt.Errorf("radio: decode MultiPolygon coordinates: %w", err)
			}
			polys = make([]GeoPolygon, 0, len(multi))
			for _, rings := range multi {
				if poly, ok := buildGeoPolygon(rings); ok {
					polys = append(polys, poly)
				}
			}
		default:
			continue
		}

		if len(polys) == 0 {
			continue
		}

		features = append(features, GeoFeature{
			Props:    f.Properties,
			Polygons: polys,
		})
	}

	return features, nil
}

// FindGeoFeature returns the properties of the first feature containing (lat, lon).
// It also tests lon+360 and lon-360 so antimeridian-crossing polygons (such as
// CQ zones 1 and 31) match without splitting geometries.
func FindGeoFeature(features []GeoFeature, lat, lon float64) (map[string]any, bool) {
	lons := [3]float64{lon, lon + 360.0, lon - 360.0}
	for i := range features {
		for j := range features[i].Polygons {
			poly := features[i].Polygons[j]
			for _, testLon := range lons {
				if polygonContains(poly, lat, testLon) {
					return features[i].Props, true
				}
			}
		}
	}
	return nil, false
}

func buildGeoPolygon(rings [][][]float64) (GeoPolygon, bool) {
	if len(rings) == 0 {
		return GeoPolygon{}, false
	}

	outer := parseGeoRing(rings[0])
	if len(outer) < 3 {
		return GeoPolygon{}, false
	}

	minLon, maxLon := outer[0][0], outer[0][0]
	minLat, maxLat := outer[0][1], outer[0][1]
	for _, pt := range outer[1:] {
		if pt[0] < minLon {
			minLon = pt[0]
		}
		if pt[0] > maxLon {
			maxLon = pt[0]
		}
		if pt[1] < minLat {
			minLat = pt[1]
		}
		if pt[1] > maxLat {
			maxLat = pt[1]
		}
	}

	var holes [][][2]float64
	if len(rings) > 1 {
		holes = make([][][2]float64, 0, len(rings)-1)
		for _, r := range rings[1:] {
			hole := parseGeoRing(r)
			if len(hole) >= 3 {
				holes = append(holes, hole)
			}
		}
	}

	return GeoPolygon{
		Outer: outer,
		Holes: holes,
		BBox:  [4]float64{minLon, minLat, maxLon, maxLat},
	}, true
}

func parseGeoRing(raw [][]float64) [][2]float64 {
	ring := make([][2]float64, 0, len(raw))
	for _, pt := range raw {
		if len(pt) < 2 {
			continue
		}
		ring = append(ring, [2]float64{pt[0], pt[1]})
	}
	return ring
}

func polygonContains(poly GeoPolygon, lat, lon float64) bool {
	if lon < poly.BBox[0] || lon > poly.BBox[2] || lat < poly.BBox[1] || lat > poly.BBox[3] {
		return false
	}
	if !pointInRing(lon, lat, poly.Outer) {
		return false
	}
	for _, hole := range poly.Holes {
		if pointInRing(lon, lat, hole) {
			return false
		}
	}
	return true
}

func pointInRing(lon, lat float64, ring [][2]float64) bool {
	inside := false
	n := len(ring)
	j := n - 1
	for i := range n {
		xi, yi := ring[i][0], ring[i][1]
		xj, yj := ring[j][0], ring[j][1]
		if (yi > lat) != (yj > lat) {
			xIntersect := xi + (lat-yi)*(xj-xi)/(yj-yi)
			if lon < xIntersect {
				inside = !inside
			}
		}
		j = i
	}
	return inside
}
