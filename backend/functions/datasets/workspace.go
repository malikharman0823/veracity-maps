package datasets

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/malikharman0823/veracity-maps/gis"
	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/services"
)

var defaultIcons = []string{
	"cinema",
	"fingerprint",
	"key",
	"locked-with-key",
	"locked",
	"person-police-officer",
	"security-lock",
	"shield",
	"unlocked",
	"video-call",
}

func (h *Handler) getOrCreateProject(sessionID, datasetID string) (*models.MapProject, *models.Dataset, error) {
	dataset, err := h.repo.GetDataset(sessionID, datasetID)
	if err != nil {
		return nil, nil, err
	}

	project, err := h.repo.GetMapProject(sessionID, datasetID)
	if err != nil {
		return nil, nil, err
	}

	if project == nil {
		datasetDir := filepath.Dir(dataset.StoragePath)
		studioCandidates := []string{
			filepath.Join(datasetDir, "mapstudio.json"),
			filepath.Join(datasetDir, "extracted", "mapstudio.json"),
			filepath.Join(datasetDir, "..", "mapstudio.json"),
			filepath.Join(datasetDir, "..", "extracted", "mapstudio.json"),
			filepath.Join(datasetDir, "..", "..", "mapstudio.json"),
			filepath.Join(datasetDir, "..", "..", "extracted", "mapstudio.json"),
		}
		var loadedFromStudio bool
		for _, c := range studioCandidates {
			if data, err := os.ReadFile(c); err == nil {
				var doc struct {
					Project struct {
						Name          string                 `json:"name"`
						Configuration map[string]interface{} `json:"configuration"`
					} `json:"project"`
					ControlPoints []*models.ControlPoint `json:"control_points"`
				}
				if err := json.Unmarshal(data, &doc); err == nil && doc.Project.Configuration != nil {
					pName := doc.Project.Name
					if pName == "" {
						pName = strings.TrimSuffix(dataset.Filename, filepath.Ext(dataset.Filename))
					}
					project = &models.MapProject{
						ID:            "proj_" + datasetID,
						DatasetID:     datasetID,
						Name:          pName,
						Configuration: doc.Project.Configuration,
					}
					if len(doc.ControlPoints) > 0 {
						for _, cp := range doc.ControlPoints {
							cp.DatasetID = datasetID
						}
						_ = h.repo.SetControlPoints(sessionID, datasetID, doc.ControlPoints)
					}
					_ = h.repo.SaveMapProject(sessionID, project)
					loadedFromStudio = true
					break
				}
			}
		}

		if !loadedFromStudio {
			name := dataset.Filename
			if ext := filepath.Ext(name); ext != "" {
				name = strings.TrimSuffix(name, ext)
			}

			centerLng := 0.0
			centerLat := 20.0
			zoom := 1.5
			if dataset.ExtractedMetadata != nil {
				if b, ok := dataset.ExtractedMetadata["bounds"].(map[string]interface{}); ok {
					minX, ok1 := b["min_x"].(float64)
					minY, ok2 := b["min_y"].(float64)
					maxX, ok3 := b["max_x"].(float64)
					maxY, ok4 := b["max_y"].(float64)
					if ok1 && ok2 && ok3 && ok4 && maxX > minX && maxY > minY {
						centerLng = (minX + maxX) / 2.0
						centerLat = (minY + maxY) / 2.0
						zoom = 15.0
					}
				}
			}

			project = &models.MapProject{
				ID:        "proj_" + datasetID,
				DatasetID: datasetID,
				Name:      name,
				Configuration: map[string]interface{}{
					"active_view": "database",
					"camera": map[string]interface{}{
						"longitude": centerLng,
						"latitude":  centerLat,
						"center":    []float64{centerLng, centerLat},
						"zoom":      zoom,
						"bearing":   0.0,
						"pitch":     0.0,
					},
					"members": func() []map[string]interface{} {
						var matchedBld *models.Building
						if buildings, err := h.repo.ListBuildings(sessionID); err == nil {
							for _, b := range buildings {
								for _, fl := range b.Floors {
									for _, dID := range fl.DatasetIDs {
										if dID == datasetID {
											matchedBld = b
											break
										}
									}
									if matchedBld != nil {
										break
									}
								}
								if matchedBld != nil {
									break
								}
							}
						}

						var membersList []map[string]interface{}
						addedIDs := make(map[string]bool)
						order := 0

						isGenericBld := func(bName string) bool {
							lower := strings.ToLower(strings.TrimSpace(bName))
							clean := strings.TrimRight(lower, " 0123456789()_-")
							return clean == "image" || clean == "images" || clean == "photo" || clean == "picture" ||
								clean == "map" || clean == "layer" || clean == "raster" || clean == "source" ||
								clean == "upload" || clean == "scan" || clean == "download" || clean == "screenshot" ||
								clean == "blueprint" || clean == "plan" || clean == "floorplan"
						}

						if matchedBld != nil && !isGenericBld(matchedBld.Name) {
							for _, fl := range matchedBld.Floors {
								for _, dID := range fl.DatasetIDs {
									if !addedIDs[dID] {
										flDs, _ := h.repo.GetDataset(sessionID, dID)
										if flDs == nil {
											continue
										}
										membersList = append(membersList, map[string]interface{}{
											"dataset_id":             dID,
											"name":                   flDs.Filename,
											"floor_label":            fl.Name,
											"floor_level":            fl.Level,
											"building_name":          matchedBld.Name,
											"is_building_floor":      true,
											"visible":                true,
											"raster_visible":         true,
											"raster_opacity":         1.0,
											"control_points_visible": true,
											"icon_points_visible":    true,
											"sort_order":             order,
										})
										addedIDs[dID] = true
										order++
									}
								}
							}
						}

						if len(membersList) == 0 {
							flLevel := 0
							flLabel := "Ground Floor"
							var bldName string
							isBf := false
							if dataset.ExtractedMetadata != nil {
								if l, ok := dataset.ExtractedMetadata["floor_level"].(int); ok {
									flLevel = l
								} else if lf, ok := dataset.ExtractedMetadata["floor_level"].(float64); ok {
									flLevel = int(lf)
								}
								if lbl, ok := dataset.ExtractedMetadata["floor_label"].(string); ok && lbl != "" {
									flLabel = lbl
								}
								if bn, ok := dataset.ExtractedMetadata["building_name"].(string); ok && bn != "" {
									bldName = bn
									isBf = true
								}
								if b, ok := dataset.ExtractedMetadata["is_building_floor"].(bool); ok {
									isBf = b
								}
							}
							membersList = append(membersList, map[string]interface{}{
								"dataset_id":             dataset.ID,
								"name":                   dataset.Filename,
								"floor_label":            flLabel,
								"floor_level":            flLevel,
								"building_name":          bldName,
								"is_building_floor":      isBf,
								"visible":                true,
								"raster_visible":         true,
								"raster_opacity":         1.0,
								"control_points_visible": true,
								"icon_points_visible":    true,
								"sort_order":             0,
							})
						}
						return membersList
					}(),
				},
			}
			_ = h.repo.SaveMapProject(sessionID, project)
		}
	}

	if project != nil && project.Configuration != nil {
		cam, _ := project.Configuration["camera"].(map[string]interface{})
		if cam != nil {
			cLng, _ := toFloat64(cam["longitude"])
			cLat, _ := toFloat64(cam["latitude"])
			if (cLng == 0 && cLat == 20) || (cLng == 0 && cLat == 0) {
				if dataset.ExtractedMetadata != nil {
					if b, ok := dataset.ExtractedMetadata["bounds"].(map[string]interface{}); ok {
						minX, _ := toFloat64(b["min_x"])
						minY, _ := toFloat64(b["min_y"])
						maxX, _ := toFloat64(b["max_x"])
						maxY, _ := toFloat64(b["max_y"])
						if maxX > minX && maxY > minY {
							centerLng := (minX + maxX) / 2.0
							centerLat := (minY + maxY) / 2.0
							cam["longitude"] = centerLng
							cam["latitude"] = centerLat
							cam["center"] = []float64{centerLng, centerLat}
							cam["zoom"] = 15.0
							_ = h.repo.SaveMapProject(sessionID, project)
						}
					}
				}
			}
		}

		rawMembers, _ := project.Configuration["members"].([]interface{})
		if len(rawMembers) > 0 {
			validMembers := make([]interface{}, 0, len(rawMembers))
			seen := make(map[string]bool)
			modified := false
			for _, rm := range rawMembers {
				if m, ok := rm.(map[string]interface{}); ok {
					memDsID, _ := m["dataset_id"].(string)
					if memDsID == datasetID {
						if !seen[memDsID] {
							validMembers = append(validMembers, m)
							seen[memDsID] = true
						} else {
							modified = true
						}
					} else if memDsID != "" {
						if _, err := h.repo.GetDataset(sessionID, memDsID); err == nil {
							if !seen[memDsID] {
								validMembers = append(validMembers, m)
								seen[memDsID] = true
							} else {
								modified = true
							}
						} else {
							modified = true
						}
					}
				}
			}
			if modified {
				project.Configuration["members"] = validMembers
				_ = h.repo.SaveMapProject(sessionID, project)
			}
		}
	}

	h.ensureDatasetControlPoints(sessionID, dataset)

	return project, dataset, nil
}

func (h *Handler) ensureDatasetControlPoints(sessionID string, ds *models.Dataset) []*models.ControlPoint {
	if ds == nil {
		return nil
	}
	existing, _ := h.repo.ListControlPoints(sessionID, ds.ID)
	if len(existing) > 0 {
		return existing
	}

	datasetDir := filepath.Dir(ds.StoragePath)
	candidates := []string{
		filepath.Join(datasetDir, "control_points.json"),
		filepath.Join(datasetDir, "extracted", "control_points.json"),
		filepath.Join(datasetDir, "..", "control_points.json"),
		filepath.Join(datasetDir, "..", "extracted", "control_points.json"),
	}
	for _, c := range candidates {
		if data, err := os.ReadFile(c); err == nil {
			var points []*models.ControlPoint
			if err := json.Unmarshal(data, &points); err == nil && len(points) > 0 {
				for _, p := range points {
					p.DatasetID = ds.ID
				}
				_ = h.repo.SetControlPoints(sessionID, ds.ID, points)
				return points
			}
		}
	}

	studioCandidates := []string{
		filepath.Join(datasetDir, "mapstudio.json"),
		filepath.Join(datasetDir, "extracted", "mapstudio.json"),
		filepath.Join(datasetDir, "..", "mapstudio.json"),
		filepath.Join(datasetDir, "..", "extracted", "mapstudio.json"),
		filepath.Join(datasetDir, "..", "..", "mapstudio.json"),
		filepath.Join(datasetDir, "..", "..", "extracted", "mapstudio.json"),
	}
	for _, c := range studioCandidates {
		if data, err := os.ReadFile(c); err == nil {
			var doc struct {
				ControlPoints []*models.ControlPoint `json:"control_points"`
			}
			if err := json.Unmarshal(data, &doc); err == nil && len(doc.ControlPoints) > 0 {
				for _, p := range doc.ControlPoints {
					p.DatasetID = ds.ID
				}
				_ = h.repo.SetControlPoints(sessionID, ds.ID, doc.ControlPoints)
				if cpBytes, err := json.MarshalIndent(doc.ControlPoints, "", "  "); err == nil {
					_ = os.WriteFile(filepath.Join(datasetDir, "control_points.json"), cpBytes, 0644)
				}
				return doc.ControlPoints
			}
		}
	}

	return nil
}

func ensureDatasetMapLayer(ds *models.Dataset) {
	if ds == nil || ds.MapLayer != nil {
		return
	}

	if ds.ExtractedMetadata == nil {
		ds.ExtractedMetadata = make(map[string]interface{})
	}

	// 1. If bounds or transform is missing, attempt to restore from metadata.json or mapstudio.json in dataset folder
	if ds.ExtractedMetadata["bounds"] == nil || ds.ExtractedMetadata["transform"] == nil {
		datasetDir := filepath.Dir(ds.StoragePath)
		candidates := []string{
			filepath.Join(datasetDir, "metadata.json"),
			filepath.Join(datasetDir, "extracted", "metadata.json"),
			filepath.Join(datasetDir, "..", "metadata.json"),
			filepath.Join(datasetDir, "..", "extracted", "metadata.json"),
			filepath.Join(datasetDir, "..", "..", "metadata.json"),
			filepath.Join(datasetDir, "..", "..", "extracted", "metadata.json"),
		}
		for _, c := range candidates {
			if data, err := os.ReadFile(c); err == nil {
				var mDoc struct {
					Bounds []float64 `json:"bounds"`
				}
				if err := json.Unmarshal(data, &mDoc); err == nil && len(mDoc.Bounds) == 4 {
					minX, minY, maxX, maxY := mDoc.Bounds[0], mDoc.Bounds[1], mDoc.Bounds[2], mDoc.Bounds[3]
					if maxX > minX && maxY > minY {
						if minX >= -180 && maxX <= 180 && minY >= -90 && maxY <= 90 {
							ds.ExtractedMetadata["bounds"] = map[string]interface{}{
								"min_x": minX,
								"min_y": minY,
								"max_x": maxX,
								"max_y": maxY,
							}
							ds.GeoreferenceStatus = "completed"
							break
						} else if math.Abs(minX) <= 20037508.35 && math.Abs(maxX) <= 20037508.35 &&
							math.Abs(minY) <= 20037508.35 && math.Abs(maxY) <= 20037508.35 {
							lng1, lat1 := gis.MercatorToWGS84(minX, minY)
							lng2, lat2 := gis.MercatorToWGS84(maxX, maxY)
							ds.ExtractedMetadata["bounds"] = map[string]interface{}{
								"min_x": lng1,
								"min_y": lat1,
								"max_x": lng2,
								"max_y": lat2,
							}
							ds.GeoreferenceStatus = "completed"
							break
						}
					}
				}
			}
		}

		studioCandidates := []string{
			filepath.Join(datasetDir, "mapstudio.json"),
			filepath.Join(datasetDir, "extracted", "mapstudio.json"),
			filepath.Join(datasetDir, "..", "mapstudio.json"),
			filepath.Join(datasetDir, "..", "extracted", "mapstudio.json"),
			filepath.Join(datasetDir, "..", "..", "mapstudio.json"),
			filepath.Join(datasetDir, "..", "..", "extracted", "mapstudio.json"),
		}
		for _, c := range studioCandidates {
			if data, err := os.ReadFile(c); err == nil {
				var doc struct {
					ControlPoints []*models.ControlPoint `json:"control_points"`
				}
				if err := json.Unmarshal(data, &doc); err == nil && len(doc.ControlPoints) >= 2 {
					wInt, _ := toFloat64(ds.ExtractedMetadata["width"])
					hInt, _ := toFloat64(ds.ExtractedMetadata["height"])
					if wInt > 0 && hInt > 0 {
						if res, err := gis.CalculateGeoreference(doc.ControlPoints, int(wInt), int(hInt), ""); err == nil && res != nil {
							ds.ExtractedMetadata["bounds"] = res.Bounds
							ds.ExtractedMetadata["transform"] = res.Transform
							ds.ExtractedMetadata["crs"] = "EPSG:4326"
							ds.ExtractedMetadata["georeference_source"] = "control_points"
							ds.GeoreferenceStatus = "completed"
							break
						}
					}
				}
			}
		}
	}

	if ds.GeoreferenceStatus != "completed" && ds.ExtractedMetadata["bounds"] == nil {
		return
	}

	var bounds interface{}
	var coordinates [][]float64
	if ds.ExtractedMetadata != nil {
		bounds = ds.ExtractedMetadata["bounds"]
		transform := ds.ExtractedMetadata["transform"]
		width, _ := toFloat64(ds.ExtractedMetadata["width"])
		height, _ := toFloat64(ds.ExtractedMetadata["height"])
		if transform != nil && width > 0 && height > 0 {
			var t []float64
			if tArr, ok := transform.([]interface{}); ok && len(tArr) == 6 {
				for _, v := range tArr {
					f, _ := toFloat64(v)
					t = append(t, f)
				}
			} else if tFloat, ok := transform.([]float64); ok && len(tFloat) == 6 {
				t = tFloat
			}
			if len(t) == 6 {
				a, b, c := t[0], -t[1], t[2]
				d, e, f := t[3], -t[4], t[5]
				project := func(ix, iy float64) []float64 {
					return []float64{
						a*ix + b*(-iy) + c,
						d*ix + e*(-iy) + f,
					}
				}
				coordinates = [][]float64{
					project(0, 0),
					project(width, 0),
					project(width, height),
					project(0, height),
				}
			}
		}

		if len(coordinates) == 0 && bounds != nil {
			if bMap, ok := bounds.(map[string]interface{}); ok {
				minX, _ := toFloat64(bMap["min_x"])
				minY, _ := toFloat64(bMap["min_y"])
				maxX, _ := toFloat64(bMap["max_x"])
				maxY, _ := toFloat64(bMap["max_y"])
				if maxX > minX && maxY > minY {
					coordinates = [][]float64{
						{minX, maxY},
						{maxX, maxY},
						{maxX, minY},
						{minX, minY},
					}
				}
			}
		}
	}

	ds.MapLayer = map[string]interface{}{
		"id":          "lyr_" + ds.ID,
		"name":        ds.Filename,
		"type":        "raster",
		"bounds":      bounds,
		"bounds_crs":  "EPSG:4326",
		"coordinates": coordinates,
	}
}

func toFloat64(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case string:
		f, err := strconv.ParseFloat(n, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func normalizeRawMembers(cfg map[string]interface{}) []interface{} {
	if cfg == nil {
		return nil
	}
	if rawMembers, ok := cfg["members"].([]interface{}); ok && len(rawMembers) > 0 {
		return rawMembers
	}
	if rawMapMembers, ok := cfg["members"].([]map[string]interface{}); ok && len(rawMapMembers) > 0 {
		out := make([]interface{}, 0, len(rawMapMembers))
		for _, m := range rawMapMembers {
			out = append(out, m)
		}
		return out
	}
	return nil
}

func (h *Handler) buildEnrichedManifest(sessionID string, project *models.MapProject, primaryDataset *models.Dataset) map[string]interface{} {
	ensureDatasetMapLayer(primaryDataset)
	cfg := project.Configuration
	if cfg == nil {
		cfg = make(map[string]interface{})
	}

	rawMembers := normalizeRawMembers(cfg)

	existingMemberIDs := make(map[string]bool)
	dedupedMembers := make([]interface{}, 0, len(rawMembers))
	for _, rm := range rawMembers {
		if m, ok := rm.(map[string]interface{}); ok {
			if dID, ok := m["dataset_id"].(string); ok && dID != "" {
				if existingMemberIDs[dID] {
					continue
				}
				existingMemberIDs[dID] = true
				dedupedMembers = append(dedupedMembers, rm)
			}
		}
	}
	rawMembers = dedupedMembers

	var matchedBld *models.Building
	if buildings, err := h.repo.ListBuildings(sessionID); err == nil {
		for _, b := range buildings {
			for _, fl := range b.Floors {
				for _, dID := range fl.DatasetIDs {
					if dID == primaryDataset.ID {
						matchedBld = b
						break
					}
				}
				if matchedBld != nil {
					break
				}
			}
			if matchedBld != nil {
				break
			}
		}
	}

	isGenericBld := func(bName string) bool {
		lower := strings.ToLower(strings.TrimSpace(bName))
		clean := strings.TrimRight(lower, " 0123456789()_-")
		return clean == "image" || clean == "images" || clean == "photo" || clean == "picture" ||
			clean == "map" || clean == "layer" || clean == "raster" || clean == "source" ||
			clean == "upload" || clean == "scan" || clean == "download" || clean == "screenshot" ||
			clean == "blueprint" || clean == "plan" || clean == "floorplan"
	}

	detachedSet := detachedMemberIDSet(cfg)
	addedAny := false
	if matchedBld != nil && !isGenericBld(matchedBld.Name) {
		for _, fl := range matchedBld.Floors {
			for _, dID := range fl.DatasetIDs {
				if !existingMemberIDs[dID] && !detachedSet[dID] {
					flDs, _ := h.repo.GetDataset(sessionID, dID)
					if flDs == nil {
						continue
					}
					rawMembers = append(rawMembers, map[string]interface{}{
						"dataset_id":             dID,
						"name":                   flDs.Filename,
						"floor_label":            fl.Name,
						"floor_level":            fl.Level,
						"building_name":          matchedBld.Name,
						"is_building_floor":      true,
						"visible":                true,
						"raster_visible":         true,
						"raster_opacity":         1.0,
						"control_points_visible": true,
						"icon_points_visible":    true,
						"sort_order":             len(rawMembers),
					})
					existingMemberIDs[dID] = true
					addedAny = true
				}
			}
		}
	}

	if addedAny {
		cfg["members"] = rawMembers
		_ = h.repo.SaveMapProject(sessionID, project)
	}

	if len(rawMembers) == 0 && !detachedSet[primaryDataset.ID] {
		flLevel := 0
		flLabel := "Ground Floor"
		var bldName string
		isBf := false
		if primaryDataset.ExtractedMetadata != nil {
			if l, ok := primaryDataset.ExtractedMetadata["floor_level"].(int); ok {
				flLevel = l
			} else if lf, ok := primaryDataset.ExtractedMetadata["floor_level"].(float64); ok {
				flLevel = int(lf)
			}
			if lbl, ok := primaryDataset.ExtractedMetadata["floor_label"].(string); ok && lbl != "" {
				flLabel = lbl
			}
			if bn, ok := primaryDataset.ExtractedMetadata["building_name"].(string); ok && bn != "" {
				bldName = bn
				isBf = true
			}
			if b, ok := primaryDataset.ExtractedMetadata["is_building_floor"].(bool); ok {
				isBf = b
			}
		}
		rawMembers = append(rawMembers, map[string]interface{}{
			"dataset_id":             primaryDataset.ID,
			"name":                   primaryDataset.Filename,
			"floor_label":            flLabel,
			"floor_level":            flLevel,
			"building_name":          bldName,
			"is_building_floor":      isBf,
			"visible":                true,
			"raster_visible":         true,
			"raster_opacity":         1.0,
			"control_points_visible": true,
			"icon_points_visible":    true,
			"sort_order":             0,
		})
	}

	enrichedMembers := make([]map[string]interface{}, 0, len(rawMembers))
	for _, rm := range rawMembers {
		m, ok := rm.(map[string]interface{})
		if !ok {
			continue
		}
		datasetID, _ := m["dataset_id"].(string)
		if datasetID == "" {
			continue
		}

		memberCopy := make(map[string]interface{})
		for k, v := range m {
			memberCopy[k] = v
		}

		ds, err := h.repo.GetDataset(sessionID, datasetID)
		if err != nil || ds == nil {
			if datasetID == primaryDataset.ID || len(rawMembers) == 1 {
				ds = primaryDataset
				datasetID = primaryDataset.ID
				memberCopy["dataset_id"] = primaryDataset.ID
			} else {
				continue
			}
		}
		if ds == nil {
			continue
		}
		ensureDatasetMapLayer(ds)
		memberCopy["dataset"] = ds
		var fmtToken string
		if ds.ExtractedMetadata != nil {
			if sf, ok := ds.ExtractedMetadata["source_format"].(string); ok && sf != "" {
				fmtToken = sf
			} else if f, ok := ds.ExtractedMetadata["format"].(string); ok && f != "" {
				fmtToken = f
			}
		}
		if fmtToken != "" {
			memberCopy["source_format"] = fmtToken
		}
		if _, hasLayerType := memberCopy["layer_type"]; !hasLayerType {
			ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(ds.Filename), "."))
			fmtLower := strings.ToLower(strings.TrimSpace(fmtToken))
			isOverlay := ds.ExtractedMetadata != nil && ds.ExtractedMetadata["overlay_workspace"] == true
			switch {
			case isOverlay,
				fmtLower == "gpkg", fmtLower == "geopackage", fmtLower == "shp", fmtLower == "shapefile",
				fmtLower == "geojson", fmtLower == "kml", fmtLower == "osm", fmtLower == "dxf", fmtLower == "dwg",
				ext == "gpkg", ext == "shp", ext == "geojson", ext == "kml", ext == "osm", ext == "dxf", ext == "dwg":
				memberCopy["layer_type"] = "vector"
			default:
				memberCopy["layer_type"] = "raster"
			}
		}
		memberCopy["georeference_status"] = ds.GeoreferenceStatus
		memberCopy["is_georeferenced"] = ds.GeoreferenceStatus == "completed" || ds.MapLayer != nil
		if memberCopy["bounds"] == nil && ds.ExtractedMetadata != nil {
			memberCopy["bounds"] = ds.ExtractedMetadata["bounds"]
		}
		if memberCopy["map_layer"] == nil && ds.MapLayer != nil {
			memberCopy["map_layer"] = ds.MapLayer
		}
		if ds.ExtractedMetadata != nil {
			if bn, ok := ds.ExtractedMetadata["building_name"].(string); ok && bn != "" {
				curBName, _ := memberCopy["building_name"].(string)
				if curBName == "" || services.IsFloorName(curBName) || !strings.EqualFold(curBName, bn) {
					memberCopy["building_name"] = bn
				}
			}
			if memberCopy["is_building_floor"] == nil {
				if isBf, ok := ds.ExtractedMetadata["is_building_floor"].(bool); ok {
					memberCopy["is_building_floor"] = isBf
				} else if memberCopy["building_name"] != nil && memberCopy["building_name"] != "" {
					memberCopy["is_building_floor"] = true
				}
			}
			if fl, ok := ds.ExtractedMetadata["floor_level"].(int); ok {
				memberCopy["floor_level"] = fl
			} else if flf, ok := ds.ExtractedMetadata["floor_level"].(float64); ok {
				memberCopy["floor_level"] = int(flf)
			}
			if flLbl, ok := ds.ExtractedMetadata["floor_label"].(string); ok && flLbl != "" {
				memberCopy["floor_label"] = flLbl
			}
		}

		fileMissing := false
		if !fileExists(ds.StoragePath) && !(ds.TilePath != "" && fileExists(ds.TilePath)) {
			if rec := h.datasetService.LocateOrRestoreDatasetImage(ds); rec != "" {
				ds.StoragePath = rec
				_ = h.repo.UpdateDataset(sessionID, ds)
			} else {
				fileMissing = true
			}
		}
		if fileMissing {
			memberCopy["file_missing"] = true
			memberCopy["raster_visible"] = false
		} else {
			if memberCopy["visible"] == nil {
				memberCopy["visible"] = true
			}
			if memberCopy["raster_visible"] == nil {
				memberCopy["raster_visible"] = true
			}
		}
		if memberCopy["raster_opacity"] == nil {
			memberCopy["raster_opacity"] = 1.0
		}

		cps := h.ensureDatasetControlPoints(sessionID, ds)
		if memberCopy["control_points_visible"] == nil {
			memberCopy["control_points_visible"] = true
			if m != nil {
				m["control_points_visible"] = true
			}
		}

		if memberCopy["icon_points_visible"] == nil {
			memberCopy["icon_points_visible"] = true
		}
		if memberCopy["annotations_visible"] == nil {
			memberCopy["annotations_visible"] = true
		}
		if memberCopy["vectors_visible"] == nil {
			memberCopy["vectors_visible"] = true
		}
		if memberCopy["floor_level"] == nil {
			memberCopy["floor_level"] = 0
		}
		if memberCopy["floor_label"] == nil || memberCopy["floor_label"] == "" {
			memberCopy["floor_label"] = memberCopy["name"]
		}

		isMBTiles := ds.TileStatus == "completed" ||
			strings.EqualFold(filepath.Ext(ds.StoragePath), ".mbtiles") ||
			(ds.MapLayer != nil && ds.MapLayer["type"] == "mbtiles")
		memberCopy["tile_status"] = ds.TileStatus
		if isMBTiles {
			memberCopy["tile_url_template"] = fmt.Sprintf("/datasets/%s/tiles/{z}/{x}/{y}", ds.ID)
			if ds.ExtractedMetadata != nil {
				if tf, ok := ds.ExtractedMetadata["tile_format"].(string); ok && tf != "" {
					memberCopy["tile_format"] = tf
				} else {
					memberCopy["tile_format"] = "png"
				}
				if ds.ExtractedMetadata["tile_min_zoom"] != nil {
					memberCopy["tile_min_zoom"] = ds.ExtractedMetadata["tile_min_zoom"]
				}
				if ds.ExtractedMetadata["tile_max_zoom"] != nil {
					memberCopy["tile_max_zoom"] = ds.ExtractedMetadata["tile_max_zoom"]
				}
				if ds.ExtractedMetadata["vector_layers"] != nil {
					memberCopy["vector_layers"] = ds.ExtractedMetadata["vector_layers"]
				}
			}
		}

		vectorCount := 0
		annCount := 0
		if ds.ExtractedMetadata != nil {
			if vf, ok := toFloat64(ds.ExtractedMetadata["vector_feature_count"]); ok && vf > 0 {
				vectorCount = int(vf)
				memberCopy["has_vectors"] = true
				memberCopy["vector_feature_count"] = vectorCount
			} else if hv, _ := ds.ExtractedMetadata["has_vectors"].(bool); hv {
				memberCopy["has_vectors"] = true
			}
			if af, ok := toFloat64(ds.ExtractedMetadata["annotation_count"]); ok && af > 0 {
				annCount = int(af)
				memberCopy["has_annotations"] = true
				memberCopy["annotation_count"] = annCount
			} else if ha, _ := ds.ExtractedMetadata["has_annotations"].(bool); ha {
				memberCopy["has_annotations"] = true
			}
			if ds.ExtractedMetadata["enhancement"] != nil {
				memberCopy["enhancement"] = ds.ExtractedMetadata["enhancement"]
			}
			if ds.ExtractedMetadata["background_removal"] != nil {
				memberCopy["background_removal"] = ds.ExtractedMetadata["background_removal"]
			}
			if ds.ExtractedMetadata["raster_transform"] != nil {
				memberCopy["raster_transform"] = ds.ExtractedMetadata["raster_transform"]
			}
		}

		iconPoints, _ := h.repo.ListIconPoints(sessionID, ds.ID, "")
		sublayers := []map[string]interface{}{
			{
				"kind":  "raster",
				"label": "Raster Overlay",
				"count": 1,
			},
			{
				"kind":  "control_point",
				"label": "Control Points",
				"count": len(cps),
			},
			{
				"kind":  "icon_point",
				"label": "Icon Points",
				"count": len(iconPoints),
			},
		}
		if vectorCount > 0 {
			sublayers = append(sublayers, map[string]interface{}{
				"kind":  "vector",
				"label": "Vector Geometry",
				"count": vectorCount,
			})
		}
		if annCount > 0 {
			sublayers = append(sublayers, map[string]interface{}{
				"kind":  "annotation",
				"label": "Vector & OCR Labels",
				"count": annCount,
			})
		}
		memberCopy["sublayers"] = sublayers

		enrichedMembers = append(enrichedMembers, memberCopy)
	}

	hasPrimary := false
	for _, em := range enrichedMembers {
		if em["dataset_id"] == primaryDataset.ID {
			hasPrimary = true
			break
		}
	}
	if !hasPrimary && primaryDataset != nil {
		ensureDatasetMapLayer(primaryDataset)
		flLevel := 0
		flLabel := "Ground Floor"
		var bldName string
		isBf := false
		if primaryDataset.ExtractedMetadata != nil {
			if l, ok := primaryDataset.ExtractedMetadata["floor_level"].(int); ok {
				flLevel = l
			} else if lf, ok := primaryDataset.ExtractedMetadata["floor_level"].(float64); ok {
				flLevel = int(lf)
			}
			if lbl, ok := primaryDataset.ExtractedMetadata["floor_label"].(string); ok && lbl != "" {
				flLabel = lbl
			}
			if bn, ok := primaryDataset.ExtractedMetadata["building_name"].(string); ok && bn != "" {
				bldName = bn
				isBf = true
			}
			if b, ok := primaryDataset.ExtractedMetadata["is_building_floor"].(bool); ok {
				isBf = b
			}
		}

		cps := h.ensureDatasetControlPoints(sessionID, primaryDataset)
		iconPoints, _ := h.repo.ListIconPoints(sessionID, primaryDataset.ID, "")

		var primaryBounds interface{}
		if primaryDataset.ExtractedMetadata != nil {
			primaryBounds = primaryDataset.ExtractedMetadata["bounds"]
		}

		primaryRasterVisible := true
		primaryFileMissing := false
		if !fileExists(primaryDataset.StoragePath) && !(primaryDataset.TilePath != "" && fileExists(primaryDataset.TilePath)) {
			if rec := h.datasetService.LocateOrRestoreDatasetImage(primaryDataset); rec != "" {
				primaryDataset.StoragePath = rec
				_ = h.repo.UpdateDataset(sessionID, primaryDataset)
			} else {
				primaryFileMissing = true
				primaryRasterVisible = false
			}
		}

		primaryMember := map[string]interface{}{
			"dataset_id":             primaryDataset.ID,
			"dataset":                primaryDataset,
			"name":                   primaryDataset.Filename,
			"floor_label":            flLabel,
			"floor_level":            flLevel,
			"building_name":          bldName,
			"is_building_floor":      isBf,
			"visible":                true,
			"raster_visible":         primaryRasterVisible,
			"file_missing":           primaryFileMissing,
			"raster_opacity":         1.0,
			"control_points_visible": true,
			"icon_points_visible":    true,
			"annotations_visible":    true,
			"vectors_visible":        true,
			"sort_order":             0,
			"bounds":                 primaryBounds,
			"map_layer":              primaryDataset.MapLayer,
			"sublayers": []map[string]interface{}{
				{
					"kind":  "raster",
					"label": "Raster Overlay",
					"count": 1,
				},
				{
					"kind":  "control_point",
					"label": "Control Points",
					"count": len(cps),
				},
				{
					"kind":  "icon_point",
					"label": "Icon Points",
					"count": len(iconPoints),
				},
			},
		}
		enrichedMembers = append([]map[string]interface{}{primaryMember}, enrichedMembers...)
	}

	activeView, _ := cfg["active_view"].(string)
	if activeView == "" {
		activeView = "database"
	}

	camMap, ok := cfg["camera"].(map[string]interface{})
	if !ok || camMap == nil {
		camMap = make(map[string]interface{})
	}
	if camMap["longitude"] == nil || camMap["latitude"] == nil {
		if centerArr, ok := camMap["center"].([]interface{}); ok && len(centerArr) == 2 {
			camMap["longitude"] = centerArr[0]
			camMap["latitude"] = centerArr[1]
		} else if centerF, ok := camMap["center"].([]float64); ok && len(centerF) == 2 {
			camMap["longitude"] = centerF[0]
			camMap["latitude"] = centerF[1]
		} else {
			camMap["longitude"] = 0.0
			camMap["latitude"] = 20.0
		}
	}
	if camMap["center"] == nil {
		lngF, _ := toFloat64(camMap["longitude"])
		latF, _ := toFloat64(camMap["latitude"])
		camMap["center"] = []float64{lngF, latF}
	}
	if camMap["zoom"] == nil {
		camMap["zoom"] = 1.5
	}
	if camMap["bearing"] == nil {
		camMap["bearing"] = 0.0
	}
	if camMap["pitch"] == nil {
		camMap["pitch"] = 0.0
	}

	allBuildings, _ := h.repo.ListBuildings(sessionID)
	outManifest := map[string]interface{}{
		"id":          project.ID,
		"dataset_id":  primaryDataset.ID,
		"name":        project.Name,
		"active_view": activeView,
		"camera":      camMap,
		"members":     enrichedMembers,
		"buildings":   allBuildings,
	}
	for _, optKey := range []string{"active_dataset_id", "min_zoom", "max_zoom", "initial_zoom", "zoom_preset", "base_layer"} {
		if cfg[optKey] != nil {
			outManifest[optKey] = cfg[optKey]
		}
	}
	return outManifest
}

func (h *Handler) adoptDatasetIntoSession(targetSessionID, sourceSessionID string, ds *models.Dataset) {
	if ds == nil || targetSessionID == "" || targetSessionID == sourceSessionID {
		return
	}
	dsCopy := *ds
	_ = h.repo.InsertDataset(targetSessionID, &dsCopy)
	if sourceSessionID != "" {
		if cps, cpErr := h.repo.ListControlPoints(sourceSessionID, ds.ID); cpErr == nil && len(cps) > 0 {
			_ = h.repo.SetControlPoints(targetSessionID, ds.ID, cps)
		}
		if existingIPs, _ := h.repo.ListIconPoints(targetSessionID, ds.ID, ""); len(existingIPs) == 0 {
			if ips, ipErr := h.repo.ListIconPoints(sourceSessionID, ds.ID, ""); ipErr == nil {
				for _, ip := range ips {
					if ip != nil {
						ipCopy := *ip
						_, _ = h.repo.CreateIconPoint(targetSessionID, &ipCopy)
					}
				}
			}
		}
	}
}

func (h *Handler) resolveOrAdoptWorkspaceDataset(r *http.Request, w http.ResponseWriter, datasetID string) (*models.Dataset, string, error) {
	ds, sessionID, err := h.resolveDatasetAndSession(r, w, datasetID)
	if err == nil && ds != nil {
		return ds, sessionID, nil
	}

	reqSessionID := models.GetSessionID(r)
	if reqSessionID != "" {
		if sess, sErr := h.repo.GetSession(reqSessionID); sErr == nil && sess != nil {
			if foundDs, foundSess, fErr := h.datasetService.FindDataset(datasetID); fErr == nil && foundDs != nil {
				h.adoptDatasetIntoSession(reqSessionID, foundSess, foundDs)
				if foundSess != "" && foundSess != reqSessionID {
					if existingProj, _ := h.repo.GetMapProject(reqSessionID, datasetID); existingProj == nil {
						if srcProj, pErr := h.repo.GetMapProject(foundSess, datasetID); pErr == nil && srcProj != nil {
							projCopy := *srcProj
							_ = h.repo.SaveMapProject(reqSessionID, &projCopy)
							for _, rm := range normalizeRawMembers(srcProj.Configuration) {
								if m, ok := rm.(map[string]interface{}); ok {
									if memID, _ := m["dataset_id"].(string); memID != "" && memID != datasetID {
										if _, gErr := h.repo.GetDataset(reqSessionID, memID); gErr != nil {
											if memDs, memSess, mErr := h.datasetService.FindDataset(memID); mErr == nil && memDs != nil {
												h.adoptDatasetIntoSession(reqSessionID, memSess, memDs)
											}
										}
									}
								}
							}
						}
					}
				}
				return foundDs, reqSessionID, nil
			}
		}
	}

	return nil, "", err
}

func (h *Handler) GetWorkspace(w http.ResponseWriter, r *http.Request, datasetID string) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is supported", nil, nil)
		return
	}

	_, sessionID, err := h.resolveOrAdoptWorkspaceDataset(r, w, datasetID)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "DATASET_NOT_FOUND", "Dataset not found", nil, nil)
		return
	}

	if h.datasetService != nil {
		_ = h.datasetService.ConsolidateSessionBuildings(sessionID)
	}

	project, dataset, err := h.getOrCreateProject(sessionID, datasetID)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "DATASET_NOT_FOUND", "Dataset not found", nil, nil)
		return
	}

	manifest := h.buildEnrichedManifest(sessionID, project, dataset)
	models.WriteJSON(w, http.StatusOK, manifest)
}

func (h *Handler) AttachWorkspaceMember(w http.ResponseWriter, r *http.Request, primaryDatasetID string) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is supported", nil, nil)
		return
	}

	_, sessionID, err := h.resolveOrAdoptWorkspaceDataset(r, w, primaryDatasetID)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "DATASET_NOT_FOUND", "Dataset not found", nil, nil)
		return
	}

	var req struct {
		DatasetID string `json:"dataset_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.DatasetID == "" {
		models.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "dataset_id is required", nil, nil)
		return
	}

	memberDataset, err := h.repo.GetDataset(sessionID, req.DatasetID)
	if err != nil {
		if foundDs, foundSess, fErr := h.datasetService.FindDataset(req.DatasetID); fErr == nil && foundDs != nil {
			_ = h.repo.InsertDataset(sessionID, foundDs)
			if cps, cpErr := h.repo.ListControlPoints(foundSess, req.DatasetID); cpErr == nil && len(cps) > 0 {
				_ = h.repo.SetControlPoints(sessionID, req.DatasetID, cps)
			}
			memberDataset = foundDs
			err = nil
		}
	}
	if err != nil || memberDataset == nil {
		models.WriteError(w, http.StatusNotFound, "DATASET_NOT_FOUND", "Target member dataset not found", nil, nil)
		return
	}

	project, primaryDataset, err := h.getOrCreateProject(sessionID, primaryDatasetID)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "DATASET_NOT_FOUND", "Primary dataset not found", nil, nil)
		return
	}

	rawMembers := normalizeRawMembers(project.Configuration)
	for _, rm := range rawMembers {
		if m, ok := rm.(map[string]interface{}); ok {
			if m["dataset_id"] == req.DatasetID {
				// Already attached; return manifest
				manifest := h.buildEnrichedManifest(sessionID, project, primaryDataset)
				models.WriteJSON(w, http.StatusOK, manifest)
				return
			}
		}
	}

	newMember := map[string]interface{}{
		"dataset_id":             memberDataset.ID,
		"name":                   memberDataset.Filename,
		"floor_label":            fmt.Sprintf("Floor %d", len(rawMembers)),
		"floor_level":            len(rawMembers),
		"visible":                true,
		"raster_visible":         true,
		"raster_opacity":         1.0,
		"control_points_visible": true,
		"icon_points_visible":    true,
		"annotations_visible":    true,
		"vectors_visible":        true,
		"sort_order":             len(rawMembers),
	}

	updateDetachedMemberIDs(project.Configuration, req.DatasetID, false)
	project.Configuration["members"] = append(rawMembers, newMember)
	_ = h.repo.SaveMapProject(sessionID, project)

	manifest := h.buildEnrichedManifest(sessionID, project, primaryDataset)
	models.WriteJSON(w, http.StatusOK, manifest)
}

func (h *Handler) PatchWorkspaceMember(w http.ResponseWriter, r *http.Request, primaryDatasetID, memberID string) {
	if r.Method != http.MethodPatch && r.Method != http.MethodPut {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only PATCH method is supported", nil, nil)
		return
	}

	_, sessionID, err := h.resolveOrAdoptWorkspaceDataset(r, w, primaryDatasetID)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "DATASET_NOT_FOUND", "Primary dataset not found", nil, nil)
		return
	}

	var patch map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "Failed to parse JSON patch", nil, nil)
		return
	}

	project, primaryDataset, err := h.getOrCreateProject(sessionID, primaryDatasetID)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "DATASET_NOT_FOUND", "Primary dataset not found", nil, nil)
		return
	}

	rawMembers := normalizeRawMembers(project.Configuration)
	updated := false
	for _, rm := range rawMembers {
		if m, ok := rm.(map[string]interface{}); ok {
			if m["dataset_id"] == memberID {
				for k, v := range patch {
					m[k] = v
				}
				updated = true
				break
			}
		}
	}

	if updated {
		project.Configuration["members"] = rawMembers
		_ = h.repo.SaveMapProject(sessionID, project)
	}

	manifest := h.buildEnrichedManifest(sessionID, project, primaryDataset)
	models.WriteJSON(w, http.StatusOK, manifest)
}

func (h *Handler) DetachWorkspaceMember(w http.ResponseWriter, r *http.Request, primaryDatasetID, memberID string) {
	if r.Method != http.MethodDelete {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only DELETE method is supported", nil, nil)
		return
	}

	_, sessionID, err := h.resolveOrAdoptWorkspaceDataset(r, w, primaryDatasetID)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "DATASET_NOT_FOUND", "Primary dataset not found", nil, nil)
		return
	}

	project, primaryDataset, err := h.getOrCreateProject(sessionID, primaryDatasetID)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "DATASET_NOT_FOUND", "Primary dataset not found", nil, nil)
		return
	}

	rawMembers := normalizeRawMembers(project.Configuration)
	remaining := make([]interface{}, 0, len(rawMembers))
	for _, rm := range rawMembers {
		if m, ok := rm.(map[string]interface{}); ok {
			if m["dataset_id"] != memberID {
				remaining = append(remaining, rm)
			}
		}
	}

	project.Configuration["members"] = remaining
	updateDetachedMemberIDs(project.Configuration, memberID, true)
	_ = h.repo.SaveMapProject(sessionID, project)

	manifest := h.buildEnrichedManifest(sessionID, project, primaryDataset)
	models.WriteJSON(w, http.StatusOK, manifest)
}

func detachedMemberIDSet(cfg map[string]interface{}) map[string]bool {
	out := make(map[string]bool)
	if cfg == nil {
		return out
	}
	switch raw := cfg["detached_member_ids"].(type) {
	case []string:
		for _, id := range raw {
			if id != "" {
				out[id] = true
			}
		}
	case []interface{}:
		for _, item := range raw {
			if id, ok := item.(string); ok && id != "" {
				out[id] = true
			}
		}
	}
	return out
}

func updateDetachedMemberIDs(cfg map[string]interface{}, memberID string, detached bool) {
	if cfg == nil || memberID == "" {
		return
	}
	set := detachedMemberIDSet(cfg)
	if detached {
		set[memberID] = true
	} else {
		delete(set, memberID)
	}
	list := make([]string, 0, len(set))
	for id := range set {
		list = append(list, id)
	}
	cfg["detached_member_ids"] = list
}

func (h *Handler) PatchWorkspaceState(w http.ResponseWriter, r *http.Request, primaryDatasetID string) {
	if r.Method != http.MethodPatch && r.Method != http.MethodPut {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only PATCH method is supported", nil, nil)
		return
	}

	_, sessionID, err := h.resolveOrAdoptWorkspaceDataset(r, w, primaryDatasetID)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "DATASET_NOT_FOUND", "Primary dataset not found", nil, nil)
		return
	}

	var patch map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "Failed to parse JSON patch", nil, nil)
		return
	}

	project, primaryDataset, err := h.getOrCreateProject(sessionID, primaryDatasetID)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "DATASET_NOT_FOUND", "Primary dataset not found", nil, nil)
		return
	}

	for k, v := range patch {
		project.Configuration[k] = v
	}
	_ = h.repo.SaveMapProject(sessionID, project)

	manifest := h.buildEnrichedManifest(sessionID, project, primaryDataset)
	models.WriteJSON(w, http.StatusOK, manifest)
}

func (h *Handler) GetWorkspaceRecords(w http.ResponseWriter, r *http.Request, primaryDatasetID string) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is supported", nil, nil)
		return
	}

	_, sessionID, err := h.resolveOrAdoptWorkspaceDataset(r, w, primaryDatasetID)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "DATASET_NOT_FOUND", "Primary dataset not found", nil, nil)
		return
	}

	project, primaryDataset, err := h.getOrCreateProject(sessionID, primaryDatasetID)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "DATASET_NOT_FOUND", "Primary dataset not found", nil, nil)
		return
	}

	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(q.Get("page_size"))
	if pageSize < 1 || pageSize > 500 {
		pageSize = 25
	}
	filterSearch := strings.ToLower(strings.TrimSpace(q.Get("search")))
	filterDataset := q.Get("member_dataset_id")
	filterKind := q.Get("kind")
	filterStatus := q.Get("status")

	manifest := h.buildEnrichedManifest(sessionID, project, primaryDataset)
	rawMembers, _ := manifest["members"].([]map[string]interface{})

	var allRecords []map[string]interface{}

	for _, m := range rawMembers {
		dsID, _ := m["dataset_id"].(string)
		if dsID == "" {
			continue
		}
		if filterDataset != "" && filterDataset != dsID {
			continue
		}

		dsName, _ := m["name"].(string)
		ds, _ := m["dataset"].(*models.Dataset)
		if ds == nil {
			ds, _ = h.repo.GetDataset(sessionID, dsID)
		}
		if ds == nil {
			continue
		}

		// 1. Raster record
		if filterKind == "" || filterKind == "raster" {
			status := ds.GeoreferenceStatus
			if filterStatus == "" || filterStatus == status {
				name := fmt.Sprintf("%s (Raster)", dsName)
				if filterSearch == "" || strings.Contains(strings.ToLower(name), filterSearch) || strings.Contains(strings.ToLower(dsName), filterSearch) {
					allRecords = append(allRecords, map[string]interface{}{
						"id":           "raster_" + ds.ID,
						"dataset_id":   ds.ID,
						"dataset_name": dsName,
						"name":         name,
						"kind":         "raster",
						"status":       status,
						"bounds":       ds.ExtractedMetadata["bounds"],
						"visible":      true,
						"updated_at":   ds.UpdatedAt,
					})
				}
			}
		}

		// 2. Control points records
		if filterKind == "" || filterKind == "control_point" {
			cps := h.ensureDatasetControlPoints(sessionID, ds)
			if ds.ExtractedMetadata != nil {
				if tRaw, ok := ds.ExtractedMetadata["transform"]; ok && tRaw != nil {
					var t []float64
					if tArr, ok := tRaw.([]interface{}); ok && len(tArr) == 6 {
						for _, v := range tArr {
							f, _ := toFloat64(v)
							t = append(t, f)
						}
					} else if tFloat, ok := tRaw.([]float64); ok && len(tFloat) == 6 {
						t = tFloat
					}
					if len(t) == 6 {
						gis.SynchronizeControlPoints(cps, t)
					}
				}
			}
			for idx, cp := range cps {
				name := fmt.Sprintf("GCP %d", idx+1)
				if filterSearch == "" || strings.Contains(strings.ToLower(name), filterSearch) || strings.Contains(strings.ToLower(dsName), filterSearch) {
					allRecords = append(allRecords, map[string]interface{}{
						"id":           cp.ID,
						"dataset_id":   ds.ID,
						"dataset_name": dsName,
						"name":         name,
						"kind":         "control_point",
						"status":       "paired",
						"longitude":    cp.Longitude,
						"latitude":     cp.Latitude,
						"image_x":      cp.ImageX,
						"image_y":      cp.ImageY,
						"pair_number":  idx + 1,
						"visible":      true,
						"updated_at":   cp.CreatedAt,
					})
				}
			}
		}

		// 3. Icon points records for this dataset
		if filterKind == "" || filterKind == "icon_point" {
			iconPoints, _ := h.repo.ListIconPoints(sessionID, ds.ID, "")
			for _, ip := range iconPoints {
				if filterSearch == "" || strings.Contains(strings.ToLower(ip.Name), filterSearch) || strings.Contains(strings.ToLower(ip.Description), filterSearch) {
					allRecords = append(allRecords, map[string]interface{}{
						"id":           ip.ID,
						"dataset_id":   ds.ID,
						"dataset_name": dsName,
						"building_id":  ip.BuildingID,
						"floor_level":  ip.FloorLevel,
						"floor_label":  ip.FloorLabel,
						"scope":        ip.Scope,
						"name":         ip.Name,
						"description":  ip.Description,
						"kind":         "icon_point",
						"status":       "placed",
						"icon_id":      ip.IconID,
						"icon_key":     ip.IconID,
						"icon_path":    ip.IconPath,
						"longitude":    ip.Longitude,
						"latitude":     ip.Latitude,
						"visible":      true,
						"updated_at":   ip.UpdatedAt,
					})
				}
			}
		}
	}

	// 4. Building-wide or session-scoped icon points
	if filterKind == "" || filterKind == "icon_point" {
		allIPs, _ := h.repo.ListIconPoints(sessionID, "", "")
		existingRecordIDs := make(map[string]bool)
		for _, r := range allRecords {
			if id, ok := r["id"].(string); ok {
				existingRecordIDs[id] = true
			}
		}
		for _, ip := range allIPs {
			if existingRecordIDs[ip.ID] {
				continue
			}
			if filterDataset != "" && ip.DatasetID != filterDataset && ip.Scope != "building" {
				continue
			}
			if filterSearch == "" || strings.Contains(strings.ToLower(ip.Name), filterSearch) || strings.Contains(strings.ToLower(ip.Description), filterSearch) {
				allRecords = append(allRecords, map[string]interface{}{
					"id":           ip.ID,
					"dataset_id":   ip.DatasetID,
					"dataset_name": "Building Point",
					"building_id":  ip.BuildingID,
					"floor_level":  ip.FloorLevel,
					"floor_label":  ip.FloorLabel,
					"scope":        ip.Scope,
					"name":         ip.Name,
					"description":  ip.Description,
					"kind":         "icon_point",
					"status":       "placed",
					"icon_id":      ip.IconID,
					"icon_key":     ip.IconID,
					"icon_path":    ip.IconPath,
					"longitude":    ip.Longitude,
					"latitude":     ip.Latitude,
					"visible":      true,
					"updated_at":   ip.UpdatedAt,
				})
			}
		}
	}

	sortField := q.Get("sort")
	sortOrder := q.Get("order")
	if sortField == "" {
		sortField = "name"
	}
	if sortOrder == "" {
		sortOrder = "asc"
	}

	sort.Slice(allRecords, func(i, j int) bool {
		valI := fmt.Sprintf("%v", allRecords[i][sortField])
		valJ := fmt.Sprintf("%v", allRecords[j][sortField])
		if sortOrder == "desc" {
			return valI > valJ
		}
		return valI < valJ
	})

	total := len(allRecords)
	totalPages := (total + pageSize - 1) / pageSize
	if totalPages == 0 {
		totalPages = 1
	}

	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}

	paged := allRecords[start:end]
	if paged == nil {
		paged = []map[string]interface{}{}
	}

	models.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"records":   paged,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
		"pages":     totalPages,
	})
}

func (h *Handler) ListIcons(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is supported", nil, nil)
		return
	}

	manifestPaths := []string{
		filepath.Join("frontend", "public", "icons", "manifest.json"),
		filepath.Join("..", "frontend", "public", "icons", "manifest.json"),
		filepath.Join("..", "..", "frontend", "public", "icons", "manifest.json"),
	}

	var catalog []map[string]interface{}
	var categories []string
	var iconIDs []string

	for _, p := range manifestPaths {
		if data, err := os.ReadFile(p); err == nil {
			data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
			var doc struct {
				Categories []string                 `json:"categories"`
				Icons      []map[string]interface{} `json:"icons"`
			}
			if json.Unmarshal(data, &doc) == nil && len(doc.Icons) > 0 {
				categories = doc.Categories
				catalog = doc.Icons
				for _, icon := range doc.Icons {
					if id, ok := icon["id"].(string); ok && id != "" {
						iconIDs = append(iconIDs, id)
					}
				}
				break
			}
		}
	}

	if len(iconIDs) == 0 {
		iconIDs = defaultIcons
		for _, name := range defaultIcons {
			catalog = append(catalog, map[string]interface{}{
				"id":        name,
				"name":      strings.Title(strings.ReplaceAll(name, "-", " ")),
				"category":  "Security & Access",
				"filename":  name + ".png",
				"path":      "/icons/" + name + ".png",
				"file_type": "png",
			})
		}
		categories = []string{"Security & Access"}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"success":    true,
		"icons":      iconIDs,
		"catalog":    catalog,
		"categories": categories,
		"data": map[string]interface{}{
			"icons":      iconIDs,
			"catalog":    catalog,
			"categories": categories,
		},
	})
}

func (h *Handler) GetIcon(w http.ResponseWriter, r *http.Request, iconName string) {
	cleanName := filepath.Base(iconName)
	ext := strings.ToLower(filepath.Ext(cleanName))

	var candidates []string
	if ext != "" {
		candidates = append(candidates, cleanName)
	} else {
		candidates = append(candidates,
			cleanName+".png",
			cleanName+".svg",
			cleanName+".webp",
			cleanName+".ico",
			cleanName+".jpg",
			cleanName+".jpeg",
		)
	}

	searchDirs := []string{
		filepath.Join("frontend", "public", "icons"),
		filepath.Join("..", "frontend", "public", "icons"),
		filepath.Join("..", "..", "frontend", "public", "icons"),
	}

	// Also search any session datasets for extracted custom icons
	sessionID := models.GetSessionID(r)
	if sessionID != "" {
		sessionDir := filepath.Join("temp", "sessions", sessionID)
		if fileExists(sessionDir) {
			_ = filepath.Walk(sessionDir, func(path string, info os.FileInfo, err error) error {
				if err == nil && info.IsDir() {
					cleanDir := filepath.ToSlash(path)
					if strings.HasSuffix(cleanDir, "/icons/assets") || strings.HasSuffix(cleanDir, "/icons") {
						searchDirs = append(searchDirs, path)
					}
				}
				return nil
			})
		}
	}

	for _, dir := range searchDirs {
		for _, candidate := range candidates {
			p := filepath.Join(dir, candidate)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				cExt := strings.ToLower(filepath.Ext(candidate))
				contentType := "image/png"
				switch cExt {
				case ".svg":
					contentType = "image/svg+xml"
				case ".webp":
					contentType = "image/webp"
				case ".ico":
					contentType = "image/x-icon"
				case ".jpg", ".jpeg":
					contentType = "image/jpeg"
				}
				w.Header().Set("Content-Type", contentType)
				w.Header().Set("Cache-Control", "public, max-age=86400")
				http.ServeFile(w, r, p)
				return
			}
		}
	}

	models.WriteError(w, http.StatusNotFound, "ICON_NOT_FOUND", "Icon not found: "+iconName, nil, nil)
}

// IconPoint Handlers
func (h *Handler) CreateIconPoint(w http.ResponseWriter, r *http.Request, datasetID string) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed", nil, nil)
		return
	}

	sessionID := models.GetSessionID(r)
	if sessionID == "" {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "No active session ID provided", nil, nil)
		return
	}

	var req struct {
		Name        string                 `json:"name"`
		Description string                 `json:"description"`
		IconID      string                 `json:"icon_id"`
		IconPath    string                 `json:"icon_path"`
		Longitude   *float64               `json:"longitude"`
		Latitude    *float64               `json:"latitude"`
		BuildingID  string                 `json:"building_id"`
		FloorLevel  int                    `json:"floor_level"`
		FloorLabel  string                 `json:"floor_label"`
		Scope       string                 `json:"scope"`
		Properties  map[string]interface{} `json:"properties"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "Failed to parse JSON body", err.Error(), nil)
		return
	}

	if req.Longitude == nil || req.Latitude == nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_COORDINATES", "Longitude and latitude are required", nil, nil)
		return
	}

	lng := *req.Longitude
	lat := *req.Latitude
	if lng < -180 || lng > 180 || lat < -90 || lat > 90 {
		models.WriteError(w, http.StatusBadRequest, "INVALID_COORDINATES", "Coordinates outside valid geographic bounds [-180, 180], [-90, 90]", nil, nil)
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "Icon Point"
	}

	iconID := strings.TrimSpace(req.IconID)
	if iconID == "" {
		iconID = "pin"
	}

	scope := req.Scope
	if scope == "" {
		if req.BuildingID != "" {
			scope = "floor"
		} else {
			scope = "dataset"
		}
	}

	pt := &models.IconPoint{
		SessionID:   sessionID,
		DatasetID:   datasetID,
		BuildingID:  req.BuildingID,
		FloorLevel:  req.FloorLevel,
		FloorLabel:  req.FloorLabel,
		Scope:       scope,
		Name:        name,
		Description: req.Description,
		IconID:      iconID,
		IconPath:    req.IconPath,
		Longitude:   lng,
		Latitude:    lat,
		Properties:  req.Properties,
	}

	created, err := h.repo.CreateIconPoint(sessionID, pt)
	if err != nil {
		models.WriteError(w, http.StatusInternalServerError, "CREATE_FAILED", err.Error(), nil, nil)
		return
	}

	models.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) ListIconPoints(w http.ResponseWriter, r *http.Request, datasetID string) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is allowed", nil, nil)
		return
	}

	sessionID := models.GetSessionID(r)
	if sessionID == "" {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "No active session ID provided", nil, nil)
		return
	}

	q := r.URL.Query()
	buildingID := q.Get("building_id")

	points, err := h.repo.ListIconPoints(sessionID, datasetID, buildingID)
	if err != nil {
		models.WriteError(w, http.StatusInternalServerError, "LIST_FAILED", err.Error(), nil, nil)
		return
	}

	models.WriteJSON(w, http.StatusOK, points)
}

func (h *Handler) GetIconPoint(w http.ResponseWriter, r *http.Request, pointID string) {
	sessionID := models.GetSessionID(r)
	var pt *models.IconPoint
	var err error

	if sessionID != "" {
		pt, err = h.repo.GetIconPoint(sessionID, pointID)
	} else {
		pt, _, err = h.repo.FindIconPoint(pointID)
	}

	if err != nil || pt == nil {
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Icon point not found", nil, nil)
		return
	}

	models.WriteJSON(w, http.StatusOK, pt)
}

func (h *Handler) UpdateIconPoint(w http.ResponseWriter, r *http.Request, pointID string) {
	if r.Method != http.MethodPut && r.Method != http.MethodPatch {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only PUT or PATCH method is allowed", nil, nil)
		return
	}

	sessionID := models.GetSessionID(r)
	var existing *models.IconPoint
	var err error

	if sessionID != "" {
		existing, err = h.repo.GetIconPoint(sessionID, pointID)
	} else {
		var sID string
		existing, sID, err = h.repo.FindIconPoint(pointID)
		sessionID = sID
	}

	if err != nil || existing == nil {
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Icon point not found", nil, nil)
		return
	}

	var req struct {
		Name        *string                `json:"name"`
		Description *string                `json:"description"`
		IconID      *string                `json:"icon_id"`
		IconKey     *string                `json:"icon_key"` // alias
		IconPath    *string                `json:"icon_path"`
		Longitude   *float64               `json:"longitude"`
		Latitude    *float64               `json:"latitude"`
		BuildingID  *string                `json:"building_id"`
		FloorLevel  *int                   `json:"floor_level"`
		FloorLabel  *string                `json:"floor_label"`
		Scope       *string                `json:"scope"`
		Properties  map[string]interface{} `json:"properties"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "Failed to parse JSON body", err.Error(), nil)
		return
	}

	if req.Name != nil {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		existing.Description = *req.Description
	}
	if req.IconID != nil && *req.IconID != "" {
		existing.IconID = *req.IconID
	} else if req.IconKey != nil && *req.IconKey != "" {
		existing.IconID = *req.IconKey
	}
	if req.IconPath != nil {
		existing.IconPath = *req.IconPath
	}
	if req.Longitude != nil {
		lng := *req.Longitude
		if lng < -180 || lng > 180 {
			models.WriteError(w, http.StatusBadRequest, "INVALID_COORDINATES", "Longitude out of bounds [-180, 180]", nil, nil)
			return
		}
		existing.Longitude = lng
	}
	if req.Latitude != nil {
		lat := *req.Latitude
		if lat < -90 || lat > 90 {
			models.WriteError(w, http.StatusBadRequest, "INVALID_COORDINATES", "Latitude out of bounds [-90, 90]", nil, nil)
			return
		}
		existing.Latitude = lat
	}
	if req.BuildingID != nil {
		existing.BuildingID = *req.BuildingID
	}
	if req.FloorLevel != nil {
		existing.FloorLevel = *req.FloorLevel
	}
	if req.FloorLabel != nil {
		existing.FloorLabel = *req.FloorLabel
	}
	if req.Scope != nil {
		existing.Scope = *req.Scope
	}
	if req.Properties != nil {
		existing.Properties = req.Properties
	}

	updated, err := h.repo.UpdateIconPoint(sessionID, pointID, existing)
	if err != nil {
		models.WriteError(w, http.StatusInternalServerError, "UPDATE_FAILED", err.Error(), nil, nil)
		return
	}

	models.WriteJSON(w, http.StatusOK, updated)
}

func (h *Handler) DeleteIconPoint(w http.ResponseWriter, r *http.Request, pointID string) {
	if r.Method != http.MethodDelete {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only DELETE method is allowed", nil, nil)
		return
	}

	sessionID := models.GetSessionID(r)
	if sessionID == "" {
		_, sID, err := h.repo.FindIconPoint(pointID)
		if err != nil {
			models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Icon point not found", nil, nil)
			return
		}
		sessionID = sID
	}

	removed, err := h.repo.DeleteIconPoint(sessionID, pointID)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", err.Error(), nil, nil)
		return
	}

	models.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"deleted": true,
		"point":   removed,
	})
}

// Building & Floor Handlers
func (h *Handler) CreateBuilding(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed", nil, nil)
		return
	}

	sessionID := models.GetSessionID(r)
	if sessionID == "" {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "No active session ID provided", nil, nil)
		return
	}

	var req struct {
		Name              string                 `json:"name"`
		Description       string                 `json:"description"`
		DefaultFloorLevel int                    `json:"default_floor_level"`
		Bounds            map[string]interface{} `json:"bounds"`
		DisplayOrder      int                    `json:"display_order"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "Failed to parse JSON body", err.Error(), nil)
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "Building"
	}

	b := &models.Building{
		SessionID:         sessionID,
		Name:              name,
		Description:       req.Description,
		DefaultFloorLevel: req.DefaultFloorLevel,
		Bounds:            req.Bounds,
		DisplayOrder:      req.DisplayOrder,
		Floors:            []*models.BuildingFloor{},
	}

	created, err := h.repo.CreateBuilding(sessionID, b)
	if err != nil {
		models.WriteError(w, http.StatusInternalServerError, "CREATE_FAILED", err.Error(), nil, nil)
		return
	}

	models.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) ListBuildings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is allowed", nil, nil)
		return
	}

	sessionID := models.GetSessionID(r)
	if sessionID == "" {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "No active session ID provided", nil, nil)
		return
	}

	if h.datasetService != nil {
		_ = h.datasetService.ConsolidateSessionBuildings(sessionID)
	}

	buildings, err := h.repo.ListBuildings(sessionID)
	if err != nil {
		models.WriteError(w, http.StatusInternalServerError, "LIST_FAILED", err.Error(), nil, nil)
		return
	}

	models.WriteJSON(w, http.StatusOK, buildings)
}

func (h *Handler) PropagateBuildingGeoreferenceHandler(w http.ResponseWriter, r *http.Request, buildingID string) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed", nil, nil)
		return
	}

	sessionID := models.GetSessionID(r)
	if sessionID == "" {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "No active session ID provided", nil, nil)
		return
	}

	if h.datasetService != nil {
		_ = h.datasetService.ConsolidateSessionBuildings(sessionID)
	}

	bld, err := h.repo.GetBuilding(sessionID, buildingID)
	if err != nil || bld == nil {
		models.WriteError(w, http.StatusNotFound, "BUILDING_NOT_FOUND", "Building not found", nil, nil)
		return
	}

	var refDataset *models.Dataset
	for _, fl := range bld.Floors {
		for _, dID := range fl.DatasetIDs {
			ds, err := h.repo.GetDataset(sessionID, dID)
			if err == nil && ds != nil && ds.GeoreferenceStatus == "completed" && ds.ExtractedMetadata != nil && ds.ExtractedMetadata["bounds"] != nil {
				refDataset = ds
				break
			}
		}
		if refDataset != nil {
			break
		}
	}

	if refDataset == nil {
		allDs, _ := h.repo.ListDatasets(sessionID)
		for _, ds := range allDs {
			if ds.GeoreferenceStatus == "completed" && ds.ExtractedMetadata != nil && ds.ExtractedMetadata["bounds"] != nil {
				refDataset = ds
				break
			}
		}
	}

	if refDataset == nil {
		models.WriteError(w, http.StatusBadRequest, "NO_GEOREFERENCE_AVAILABLE", "No georeferenced floor found to propagate", nil, nil)
		return
	}

	if err := services.PropagateBuildingGeoreference(h.repo, h.datasetService.StorageManager(), sessionID, refDataset); err != nil {
		models.WriteError(w, http.StatusInternalServerError, "PROPAGATION_FAILED", err.Error(), nil, nil)
		return
	}

	updatedBld, _ := h.repo.GetBuilding(sessionID, buildingID)
	models.WriteJSON(w, http.StatusOK, updatedBld)
}

func (h *Handler) GetBuilding(w http.ResponseWriter, r *http.Request, buildingID string) {
	sessionID := models.GetSessionID(r)
	if sessionID == "" {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "No active session ID provided", nil, nil)
		return
	}

	b, err := h.repo.GetBuilding(sessionID, buildingID)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Building not found", nil, nil)
		return
	}

	models.WriteJSON(w, http.StatusOK, b)
}

func (h *Handler) UpdateBuilding(w http.ResponseWriter, r *http.Request, buildingID string) {
	if r.Method != http.MethodPut && r.Method != http.MethodPatch {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only PUT or PATCH method is allowed", nil, nil)
		return
	}

	sessionID := models.GetSessionID(r)
	if sessionID == "" {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "No active session ID provided", nil, nil)
		return
	}

	existing, err := h.repo.GetBuilding(sessionID, buildingID)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Building not found", nil, nil)
		return
	}

	var req struct {
		Name              *string                `json:"name"`
		Description       *string                `json:"description"`
		DefaultFloorLevel *int                   `json:"default_floor_level"`
		Bounds            map[string]interface{} `json:"bounds"`
		DisplayOrder      *int                   `json:"display_order"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "Failed to parse JSON body", err.Error(), nil)
		return
	}

	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		existing.Description = *req.Description
	}
	if req.DefaultFloorLevel != nil {
		existing.DefaultFloorLevel = *req.DefaultFloorLevel
	}
	if req.Bounds != nil {
		existing.Bounds = req.Bounds
	}
	if req.DisplayOrder != nil {
		existing.DisplayOrder = *req.DisplayOrder
	}

	updated, err := h.repo.UpdateBuilding(sessionID, buildingID, existing)
	if err != nil {
		models.WriteError(w, http.StatusInternalServerError, "UPDATE_FAILED", err.Error(), nil, nil)
		return
	}

	models.WriteJSON(w, http.StatusOK, updated)
}

func (h *Handler) DeleteBuilding(w http.ResponseWriter, r *http.Request, buildingID string) {
	if r.Method != http.MethodDelete {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only DELETE method is allowed", nil, nil)
		return
	}

	sessionID := models.GetSessionID(r)
	if sessionID == "" {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "No active session ID provided", nil, nil)
		return
	}

	removed, err := h.repo.DeleteBuilding(sessionID, buildingID)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", err.Error(), nil, nil)
		return
	}

	models.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"deleted":  true,
		"building": removed,
	})
}

func (h *Handler) AddBuildingFloor(w http.ResponseWriter, r *http.Request, buildingID string) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed", nil, nil)
		return
	}

	sessionID := models.GetSessionID(r)
	if sessionID == "" {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "No active session ID provided", nil, nil)
		return
	}

	var req struct {
		Level        int      `json:"level"`
		Name         string   `json:"name"`
		DatasetIDs   []string `json:"dataset_ids"`
		DisplayOrder int      `json:"display_order"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "Failed to parse JSON body", err.Error(), nil)
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		switch req.Level {
		case -2:
			name = "Basement 2"
		case -1:
			name = "Basement 1"
		case 0:
			name = "Ground Floor"
		case 1:
			name = "First Floor"
		case 2:
			name = "Second Floor"
		case 3:
			name = "Third Floor"
		default:
			if req.Level < 0 {
				name = fmt.Sprintf("Basement %d", -req.Level)
			} else {
				name = fmt.Sprintf("Floor %d", req.Level)
			}
		}
	}

	floor := &models.BuildingFloor{
		Level:        req.Level,
		Name:         name,
		DatasetIDs:   req.DatasetIDs,
		DisplayOrder: req.DisplayOrder,
	}

	added, err := h.repo.AddFloor(sessionID, buildingID, floor)
	if err != nil {
		models.WriteError(w, http.StatusInternalServerError, "ADD_FLOOR_FAILED", err.Error(), nil, nil)
		return
	}

	models.WriteJSON(w, http.StatusCreated, added)
}

func (h *Handler) UpdateBuildingFloor(w http.ResponseWriter, r *http.Request, buildingID, floorID string) {
	if r.Method != http.MethodPut && r.Method != http.MethodPatch {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only PUT or PATCH method is allowed", nil, nil)
		return
	}

	sessionID := models.GetSessionID(r)
	if sessionID == "" {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "No active session ID provided", nil, nil)
		return
	}

	var req struct {
		Level        *int     `json:"level"`
		Name         *string  `json:"name"`
		DatasetIDs   []string `json:"dataset_ids"`
		DisplayOrder *int     `json:"display_order"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "Failed to parse JSON body", err.Error(), nil)
		return
	}

	b, err := h.repo.GetBuilding(sessionID, buildingID)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Building not found", nil, nil)
		return
	}

	var target *models.BuildingFloor
	for _, f := range b.Floors {
		if f.ID == floorID {
			target = f
			break
		}
	}

	if target == nil {
		models.WriteError(w, http.StatusNotFound, "FLOOR_NOT_FOUND", "Floor not found", nil, nil)
		return
	}

	if req.Level != nil {
		target.Level = *req.Level
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		target.Name = strings.TrimSpace(*req.Name)
	}
	if req.DatasetIDs != nil {
		target.DatasetIDs = req.DatasetIDs
	}
	if req.DisplayOrder != nil {
		target.DisplayOrder = *req.DisplayOrder
	}

	updated, err := h.repo.UpdateFloor(sessionID, buildingID, floorID, target)
	if err != nil {
		models.WriteError(w, http.StatusInternalServerError, "UPDATE_FLOOR_FAILED", err.Error(), nil, nil)
		return
	}

	models.WriteJSON(w, http.StatusOK, updated)
}

func (h *Handler) DeleteBuildingFloor(w http.ResponseWriter, r *http.Request, buildingID, floorID string) {
	if r.Method != http.MethodDelete {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only DELETE method is allowed", nil, nil)
		return
	}

	sessionID := models.GetSessionID(r)
	if sessionID == "" {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "No active session ID provided", nil, nil)
		return
	}

	if err := h.repo.DeleteFloor(sessionID, buildingID, floorID); err != nil {
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", err.Error(), nil, nil)
		return
	}

	models.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"deleted": true,
	})
}
