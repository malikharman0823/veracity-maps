package services

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/malikharman0823/veracity-maps/gis"
	"github.com/malikharman0823/veracity-maps/models"
)

type resolvedTerrainSource struct {
	SrcPath      string
	Bounds       []float64
	CRS          string
	DatasetID    string
	LayerID      string
	AssocDEMPath string
}

// resolveDEMSourcePath returns the original uploaded raster (StoragePath) before any PNG preview (ProcessedPath),
// ensuring original PNG/JPG/GeoTIFF bytes and georeferencing/world files are never replaced or altered.
func (s *ProcessingService) resolveDEMSourcePath(datasetID string) string {
	if s.sessionRepo != nil && strings.TrimSpace(datasetID) != "" {
		if ds, _, err := s.sessionRepo.FindDataset(datasetID); err == nil && ds != nil {
			if ds.StoragePath != "" {
				if _, statErr := os.Stat(ds.StoragePath); statErr == nil {
					return ds.StoragePath
				}
			}
			if ds.ProcessedPath != "" {
				if _, statErr := os.Stat(ds.ProcessedPath); statErr == nil {
					return ds.ProcessedPath
				}
			}
		}
	}
	p, _, _ := s.resolveRasterPathAndBounds(datasetID)
	return p
}

// resolveTerrainInput resolves a Map Layer (layer_id and/or raster_dataset_id) plus optional associated DEM.
func (s *ProcessingService) resolveTerrainInput(ctx context.Context, userID, mapID, layerID, datasetID, elevDatasetID string) resolvedTerrainSource {
	res := resolvedTerrainSource{
		DatasetID: strings.TrimSpace(datasetID),
		LayerID:   strings.TrimSpace(layerID),
		CRS:       "EPSG:4326",
	}

	if res.LayerID != "" && s.gisService != nil && s.gisService.GetGISRepo() != nil {
		if lyr, err := s.gisService.GetGISRepo().GetLayer(ctx, res.LayerID); err == nil && lyr != nil {
			if res.DatasetID == "" && lyr.DatasetID != "" {
				res.DatasetID = lyr.DatasetID
			}
			if len(lyr.Bounds) == 4 {
				res.Bounds = lyr.Bounds
			}
			if lyr.CRS != "" {
				res.CRS = lyr.CRS
			}
			if mapID == "" && lyr.MapID != "" {
				mapID = lyr.MapID
			}
			if s.gisService.GetGISRepo() != nil && lyr.Metadata != nil {
				if srcDem, ok := lyr.Metadata["source_dem_dataset_id"].(string); ok && srcDem != "" && elevDatasetID == "" {
					elevDatasetID = srcDem
				}
			}
		}
	}

	if res.DatasetID != "" {
		res.SrcPath = s.resolveDEMSourcePath(res.DatasetID)
		_, dsBounds, dsCRS := s.resolveRasterPathAndBounds(res.DatasetID)
		if len(res.Bounds) != 4 && len(dsBounds) == 4 {
			res.Bounds = dsBounds
		}
		if res.CRS == "" && dsCRS != "" {
			res.CRS = dsCRS
		}
	}

	if elevDatasetID != "" {
		res.AssocDEMPath = s.resolveDEMSourcePath(elevDatasetID)
	} else if mapID != "" && s.gisService != nil && s.gisService.GetGISRepo() != nil {
		// Look for an associated GeoTIFF DEM layer in the same workspace
		if layers, err := s.gisService.GetGISRepo().GetLayers(ctx, mapID); err == nil {
			for _, l := range layers {
				if l.LayerType == "raster" && l.DatasetID != "" && l.DatasetID != res.DatasetID {
					cand := s.resolveDEMSourcePath(l.DatasetID)
					if isGeoTIFFRasterPath(cand) {
						res.AssocDEMPath = cand
						break
					}
				}
			}
		}
	}
	return res
}

// GetTerrainEngines reports available terrain engines (GDAL, WhiteboxTools, optional RichDEM, Depth Anything V2, COLMAP).
func (s *ProcessingService) GetTerrainEngines(ctx context.Context) (*gis.TerrainEnginesResponse, error) {
	return gis.GetTerrainEngines(ctx)
}

// InspectTerrainDEM validates a DEM raster and performs AI-assisted DEM/terrain/quality inspection.
func (s *ProcessingService) InspectTerrainDEM(ctx context.Context, rasterDatasetID string) (*gis.TerrainInspectResponse, error) {
	srcPath := s.resolveDEMSourcePath(rasterDatasetID)
	if strings.TrimSpace(srcPath) == "" {
		return nil, models.ErrNotFound
	}
	return gis.InspectDEMRaster(ctx, srcPath)
}

// InspectTerrainLayer inspects any PNG, JPG, JPEG, or GeoTIFF Map Layer and classifies it into A/B/C/D.
func (s *ProcessingService) InspectTerrainLayer(ctx context.Context, userID, mapID, layerID, datasetID, elevDatasetID string, overlappingCount int) (*gis.ImageLayerInspectResult, error) {
	resolved := s.resolveTerrainInput(ctx, userID, mapID, layerID, datasetID, elevDatasetID)
	if strings.TrimSpace(resolved.SrcPath) == "" {
		return nil, models.ErrNotFound
	}
	return gis.InspectImageLayer(ctx, resolved.SrcPath, resolved.Bounds, resolved.CRS, resolved.AssocDEMPath, overlappingCount)
}

// ReconstructTerrainSurface builds a validated elevation GeoTIFF from a Map Layer via Mode A, B, or C.
func (s *ProcessingService) ReconstructTerrainSurface(ctx context.Context, userID, mapID, layerID, datasetID, mode, elevDatasetID string, inputDSIDs []string, refMin, refMax *float64) (*gis.TerrainReconstructResult, error) {
	resolved := s.resolveTerrainInput(ctx, userID, mapID, layerID, datasetID, elevDatasetID)
	if strings.TrimSpace(resolved.SrcPath) == "" {
		return nil, models.ErrNotFound
	}
	var imgPaths []string
	for _, id := range inputDSIDs {
		if p := s.resolveDEMSourcePath(id); p != "" {
			imgPaths = append(imgPaths, p)
		}
	}
	outPath := filepath.Join(s.tempDir, "terrain_reconstruct", filepath.Base(resolved.SrcPath)+".dem.tif")
	return gis.ReconstructTerrainSurface(ctx, gis.TerrainReconstructParams{
		RasterPath:            resolved.SrcPath,
		OutputDEMPath:         outPath,
		Mode:                  mode,
		Bounds:                resolved.Bounds,
		CRS:                   resolved.CRS,
		ElevationDatasetPath:  resolved.AssocDEMPath,
		InputImagePaths:       imgPaths,
		ReferenceMinElevation: refMin,
		ReferenceMaxElevation: refMax,
	})
}

// RecommendTerrainParameters returns AI-assisted hillshade and contour parameter recommendations.
func (s *ProcessingService) RecommendTerrainParameters(ctx context.Context, rasterDatasetID string) (*gis.TerrainInspectResponse, error) {
	srcPath := s.resolveDEMSourcePath(rasterDatasetID)
	if strings.TrimSpace(srcPath) == "" {
		return nil, models.ErrNotFound
	}
	return gis.RecommendTerrainParameters(ctx, srcPath)
}

func isGeoTIFFRasterPath(p string) bool {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(p)))
	return ext == ".tif" || ext == ".tiff"
}
