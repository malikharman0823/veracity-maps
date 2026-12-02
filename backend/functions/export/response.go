package export

type ExportResponse struct {
	ExportID    string `json:"export_id"`
	Status      string `json:"status"`
	Format      string `json:"format"`
	Filename    string `json:"filename"`
	DownloadURL string `json:"download_url"`
	FileSize    int64  `json:"file_size"`
	TileCount   int    `json:"tile_count"`
	MinZoom     int    `json:"min_zoom"`
	MaxZoom     int    `json:"max_zoom"`
}
