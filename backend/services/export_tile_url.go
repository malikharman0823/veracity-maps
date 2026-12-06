package services

// TileURLExportRequest contains the configuration
// required to generate a custom base layer ZIP.
type TileURLExportRequest struct {
	// Tile source type: xyz (initial implementation).
	SourceType string `json:"source_type"`

	// Base layer information.
	Name string `json:"name"`
	ID   string `json:"id"`

	// XYZ URL template containing {z}, {x}, {y}.
	URLTemplate string `json:"url_template"`

	// Optional attribution for the tile provider.
	Attribution string `json:"attribution,omitempty"`

	// Geographic bounds: [west, south, east, north].
	Bounds []float64 `json:"bounds"`

	// Zoom configuration.
	MinZoom *int `json:"min_zoom,omitempty"`
	MaxZoom *int `json:"max_zoom,omitempty"`

	// Current Viewscape package uses 256px tiles.
	TileSize int `json:"tile_size,omitempty"`

	// Tile format: "png" (default) or "pbf".
	TileFormat string `json:"tile_format,omitempty"`

	// Number of parallel download workers.
	Workers int `json:"workers,omitempty"`

	// Optional output ZIP filename.
	OutputName string `json:"output_name,omitempty"`
}
