package services

import (
	"fmt"
	"math"
)

type xyzTileCoord struct {
	z, x, y int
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

// CalculateXYZTilesForBounds returns unique Web Mercator XYZ tile coordinates
// intersecting bounds [west, south, east, north] across zoom levels minZoom..maxZoom inclusive.
func CalculateXYZTilesForBounds(bounds []float64, minZoom, maxZoom int) ([]xyzTileCoord, error) {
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

	seen := make(map[xyzTileCoord]struct{})
	var tiles []xyzTileCoord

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
			width := int64(maxX - minX + 1)
			height := int64(maxY - minY + 1)
			if width > 0 && height > 0 {
				if width > int64(maxTileURLExportTiles) || height > int64(maxTileURLExportTiles) ||
					width*height > int64(maxTileURLExportTiles) ||
					int64(len(tiles))+width*height > int64(maxTileURLExportTiles)*2 {
					return nil, fmt.Errorf("export exceeds maximum allowed %d tiles", maxTileURLExportTiles)
				}
			}
			for x := minX; x <= maxX; x++ {
				for y := minY; y <= maxY; y++ {
					tc := xyzTileCoord{z: z, x: x, y: y}
					if _, dup := seen[tc]; !dup {
						seen[tc] = struct{}{}
						tiles = append(tiles, tc)
						if len(tiles) > maxTileURLExportTiles {
							return nil, fmt.Errorf("export exceeds maximum allowed %d tiles", maxTileURLExportTiles)
						}
					}
				}
			}
		}
	}

	return tiles, nil
}
