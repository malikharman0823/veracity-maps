package services

import (
	"fmt"
	"math"
)

type XYZTileCoord struct {
	Z, X, Y int
}

func lonLatToTileXYZ(lon, lat float64, z int) (int, int) {
	latC := math.Max(-85.05112878, math.Min(85.05112878, lat))
	n := math.Pow(2, float64(z))
	x := int(math.Floor((lon + 180.0) / 360.0 * n))
	latRad := latC * math.Pi / 180.0
	y := int(math.Floor((1.0 - math.Asinh(math.Tan(latRad))/math.Pi) / 2.0 * n))
	maxCoord := (1 << uint(z)) - 1
	if x < 0 {
		x = 0
	} else if x > maxCoord {
		x = maxCoord
	}
	if y < 0 {
		y = 0
	} else if y > maxCoord {
		y = maxCoord
	}
	return x, y
}

// ZoomTileCount holds the number of intersecting tiles at a single zoom level.
type ZoomTileCount struct {
	Zoom  int   `json:"zoom"`
	Count int64 `json:"count"`
}

// CountXYZTilesForBounds calculates the total and per-zoom tile count in O(zooms) without allocating tile slices.
func CountXYZTilesForBounds(bounds []float64, minZoom, maxZoom int) (int64, []ZoomTileCount, error) {
	if len(bounds) != 4 {
		return 0, nil, fmt.Errorf("bounds must contain [west, south, east, north]")
	}

	west, south, east, north := bounds[0], bounds[1], bounds[2], bounds[3]
	if south > north {
		south, north = north, south
	}

	if minZoom < 0 || maxZoom > maxTileURLExportZoom || minZoom > maxZoom {
		return 0, nil, fmt.Errorf("zoom range must satisfy 0 <= min_zoom <= max_zoom <= %d", maxTileURLExportZoom)
	}

	var spans [][2]float64
	if west > east {
		spans = [][2]float64{{west, 180.0}, {-180.0, east}}
	} else {
		spans = [][2]float64{{west, east}}
	}

	var total int64
	perZoom := make([]ZoomTileCount, 0, maxZoom-minZoom+1)

	for z := minZoom; z <= maxZoom; z++ {
		var zCount int64
		for _, sp := range spans {
			minX, maxY := lonLatToTileXYZ(sp[0], south, z)
			maxX, minY := lonLatToTileXYZ(sp[1], north, z)
			if minX > maxX {
				minX, maxX = maxX, minX
			}
			if minY > maxY {
				minY, maxY = maxY, minY
			}
			zCount += int64(maxX-minX+1) * int64(maxY-minY+1)
		}
		total += zCount
		perZoom = append(perZoom, ZoomTileCount{Zoom: z, Count: zCount})
	}

	return total, perZoom, nil
}

// CalculateXYZTilesForBounds returns unique Web Mercator XYZ tile coordinates
// intersecting bounds [west, south, east, north] across zoom levels minZoom..maxZoom inclusive.
func CalculateXYZTilesForBounds(bounds []float64, minZoom, maxZoom int) ([]XYZTileCoord, error) {
	if len(bounds) != 4 {
		return nil, fmt.Errorf("bounds must contain [west, south, east, north]")
	}

	west, south, east, north := bounds[0], bounds[1], bounds[2], bounds[3]
	if south > north {
		south, north = north, south
	}

	if minZoom < 0 || maxZoom > maxTileURLExportZoom || minZoom > maxZoom {
		return nil, fmt.Errorf("zoom range must satisfy 0 <= min_zoom <= max_zoom <= %d", maxTileURLExportZoom)
	}

	var spans [][2]float64
	if west > east {
		spans = [][2]float64{{west, 180.0}, {-180.0, east}}
	} else {
		spans = [][2]float64{{west, east}}
	}

	seen := make(map[XYZTileCoord]struct{})
	var tiles []XYZTileCoord

	for z := minZoom; z <= maxZoom; z++ {
		for _, sp := range spans {
			minX, maxY := lonLatToTileXYZ(sp[0], south, z)
			maxX, minY := lonLatToTileXYZ(sp[1], north, z)
			if minX > maxX {
				minX, maxX = maxX, minX
			}
			if minY > maxY {
				minY, maxY = maxY, minY
			}
			for x := minX; x <= maxX; x++ {
				for y := minY; y <= maxY; y++ {
					tc := XYZTileCoord{Z: z, X: x, Y: y}
					if _, dup := seen[tc]; !dup {
						seen[tc] = struct{}{}
						tiles = append(tiles, tc)
					}
				}
			}
		}
	}

	return tiles, nil
}
