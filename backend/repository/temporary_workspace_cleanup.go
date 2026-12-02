package repository

import (
	"context"
	"maps"

	"github.com/malikharman0823/veracity-maps/models"
)

func (r *MemoryGISRepository) SetOverlayWorkspaceOnly(workspaceID, layerID string, workspaceOnly bool) (*models.MapLayer, error) {
	r.mu.Lock()
	layer := r.layers[layerID]
	if !layer.IsOverlayWorkspaceLayer() || layer.MapID != workspaceID {
		r.mu.Unlock()
		return nil, models.ErrLayerNotFound
	}
	// Layer snapshots can still hold the original metadata map.
	if layer.IsOverlayWorkspaceOnly() != workspaceOnly {
		metadata := maps.Clone(layer.Metadata)
		metadata[models.OverlayWorkspaceOnlyMetadata] = workspaceOnly
		layer.Metadata = metadata
	}
	r.mu.Unlock()
	return r.GetLayer(context.Background(), layerID)
}

// TemporaryWorkspaceScope includes dataset IDs whose files have already been deleted.
func (r *SessionRepository) TemporaryWorkspaceScope(sessionID string) (map[string]bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	session := r.sessions[sessionID]
	if session == nil {
		return nil, ErrSessionNotFound
	}
	scope := map[string]bool{sessionID: true}
	for id := range session.Datasets {
		scope[id] = true
	}
	for id := range session.deletedDatasetIDs {
		scope[id] = true
	}
	return scope, nil
}

// HasExternalTemporaryReferences prevents clearing source files still used by
// a different workspace. No ownership or user permissions are involved.
func (r *MemoryGISRepository) HasExternalTemporaryReferences(scope, sources map[string]bool) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, layer := range r.layers {
		if layer.MapID != "" && !scope[layer.MapID] && sources[layer.DatasetID] {
			return true
		}
	}
	return false
}

func (r *MemoryWorkspaceRegistryRepository) HasExternalTemporaryReferences(scope, sources map[string]bool) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, dataset := range r.datasets {
		if !scope[dataset.WorkspaceID] && sources[dataset.SourceDatasetID] {
			return true
		}
	}
	for _, raster := range r.rasters {
		if !scope[raster.WorkspaceID] && sources[raster.DatasetID] {
			return true
		}
	}
	return false
}

func (r *MemoryBaseLayerRepository) HasExternalTemporaryReferences(scope, sources map[string]bool) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, selection := range r.workspaceLayers {
		if scope[selection.WorkspaceID] {
			continue
		}
		if layer := r.baseLayers[selection.BaseLayerID]; layer != nil && sources[layer.DatasetID] {
			return true
		}
	}
	return false
}

// TemporaryWorkspaceLayerIDs snapshots owned layers and layers that reference
// the workspace's sources. The latter can be dependencies of active jobs.
func (r *MemoryGISRepository) TemporaryWorkspaceLayerIDs(scope map[string]bool) (owned, dependencies map[string]bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	owned = make(map[string]bool)
	dependencies = make(map[string]bool)
	record := func(id string, owner gisLayerScope) {
		if owner.belongsTo(scope) {
			owned[id] = true
			dependencies[id] = true
		} else if scope[owner.datasetID] {
			dependencies[id] = true
		}
	}
	for id, layer := range r.layers {
		record(id, gisLayerScope{mapID: layer.MapID, datasetID: layer.DatasetID})
	}
	for id, owner := range r.deletedLayerScopes {
		record(id, owner)
	}
	return owned, dependencies
}

func (r *MemoryGISRepository) TemporaryDatasetLayerIDs(datasetID string) map[string]bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ids := make(map[string]bool)
	for id, layer := range r.layers {
		if layer.DatasetID == datasetID {
			ids[id] = true
		}
	}
	for id, owner := range r.deletedLayerScopes {
		if owner.datasetID == datasetID {
			ids[id] = true
		}
	}
	return ids
}

func (r *MemoryGISRepository) ForgetTemporaryWorkspace(scope, layerIDs map[string]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id := range layerIDs {
		delete(r.layers, id)
		delete(r.fields, id)
		delete(r.styles, id)
		delete(r.deletedLayerScopes, id)
	}
	for id, feature := range r.features {
		if layerIDs[feature.LayerID] {
			delete(r.features, id)
		}
	}
	for id, records := range r.history {
		kept := records[:0]
		for _, record := range records {
			if !layerIDs[record.LayerID] {
				kept = append(kept, record)
			}
		}
		clear(records[len(kept):])
		if len(kept) == 0 {
			delete(r.history, id)
		} else {
			r.history[id] = kept
		}
	}
	for id, group := range r.groups {
		if scope[group.MapID] {
			delete(r.groups, id)
		}
	}
	for id, query := range r.queries {
		if scope[query.MapID] || layerIDs[query.LayerID] {
			delete(r.queries, id)
		}
	}
	for id := range scope {
		delete(r.datasetLayers, id)
	}
}

func (r *MemoryWorkspaceRegistryRepository) ForgetTemporaryWorkspace(scope map[string]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, dataset := range r.datasets {
		if scope[dataset.WorkspaceID] {
			delete(r.datasets, id)
		}
	}
	for id, layer := range r.layers {
		if scope[layer.WorkspaceID] {
			delete(r.layers, id)
		}
	}
	for id, raster := range r.rasters {
		if scope[raster.WorkspaceID] {
			delete(r.rasters, id)
		}
	}
}

func (r *MemoryWorkspaceRegistryRepository) ForgetOverlayLayer(workspaceID, layerID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, layer := range r.layers {
		if layer.WorkspaceID == workspaceID && layer.GISLayerID == layerID {
			delete(r.layers, id)
		}
	}
}

func (r *MemoryWorkspaceRegistryRepository) ForgetOverlayDataset(workspaceID, datasetID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, dataset := range r.datasets {
		if dataset.WorkspaceID == workspaceID && dataset.SourceDatasetID == datasetID {
			delete(r.datasets, id)
		}
	}
	for id, layer := range r.layers {
		if layer.WorkspaceID == workspaceID && layer.SourceDatasetID == datasetID {
			delete(r.layers, id)
		}
	}
}

func (r *MemoryBaseLayerRepository) ForgetTemporaryWorkspace(scope map[string]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, selection := range r.workspaceLayers {
		if scope[selection.WorkspaceID] {
			delete(r.workspaceLayers, id)
		}
	}
	for id, preferences := range r.viewPreferences {
		if scope[preferences.WorkspaceID] {
			delete(r.viewPreferences, id)
		}
	}
	for id, layer := range r.baseLayers {
		if scope[layer.DatasetID] && !layer.IsDefault {
			delete(r.baseLayers, id)
		}
	}
}

func (r *MemoryProcessingRepository) ForgetTemporaryWorkspace(scope, layerIDs, jobIDs map[string]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id := range jobIDs {
		delete(r.jobs, id)
		delete(r.inputs, id)
		delete(r.outputs, id)
		delete(r.logs, id)
		delete(r.errors, id)
	}
	for id, rules := range r.rules {
		kept := rules[:0]
		for _, rule := range rules {
			if !scope[rule.MapID] && !layerIDs[rule.LayerID] {
				kept = append(kept, rule)
			}
		}
		if len(kept) == 0 {
			delete(r.rules, id)
		} else {
			r.rules[id] = kept
		}
	}
	for id, preset := range r.presets {
		if scope[preset.MapID] || scope[preset.ProjectID] {
			delete(r.presets, id)
		}
	}
}
