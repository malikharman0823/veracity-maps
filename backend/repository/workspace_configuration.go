package repository

import "encoding/json"

func pruneWorkspaceDataset(configuration map[string]interface{}, datasetID string) {
	if configuration["primary_dataset_id"] == datasetID {
		configuration["primary_dataset_id"] = ""
		configuration["camera"] = nil
	}
	if members, ok := configuration["members"].([]interface{}); ok {
		kept := make([]interface{}, 0, len(members))
		for _, item := range members {
			if item != datasetID {
				kept = append(kept, item)
			}
		}
		configuration["members"] = kept
	}
}

func copyWorkspaceConfiguration(configuration map[string]interface{}) (map[string]interface{}, error) {
	data, err := json.Marshal(configuration)
	if err != nil {
		return nil, err
	}
	var result map[string]interface{}
	err = json.Unmarshal(data, &result)
	return result, err
}

// WorkspaceConfiguration returns a detached JSON snapshot of the active workspace.
func (r *SessionRepository) WorkspaceConfiguration(sessionID string) (map[string]interface{}, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	session, ok := r.sessions[sessionID]
	if !ok {
		return nil, ErrSessionNotFound
	}
	return copyWorkspaceConfiguration(session.MapConfig)
}

// PatchWorkspaceConfiguration merges fields atomically without durable storage.
func (r *SessionRepository) PatchWorkspaceConfiguration(sessionID string, patch map[string]interface{}) (map[string]interface{}, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, ok := r.sessions[sessionID]
	if !ok {
		return nil, ErrSessionNotFound
	}
	if id, ok := patch["primary_dataset_id"].(string); ok && id != "" {
		if _, exists := session.Datasets[id]; !exists {
			return nil, ErrDatasetNotFound
		}
	}
	if members, ok := patch["members"].([]interface{}); ok {
		for _, item := range members {
			id, _ := item.(string)
			if _, exists := session.Datasets[id]; !exists {
				return nil, ErrDatasetNotFound
			}
		}
	}
	copy, err := copyWorkspaceConfiguration(patch)
	if err != nil {
		return nil, err
	}
	if session.MapConfig == nil {
		session.MapConfig = make(map[string]interface{})
	}
	for key, value := range copy {
		session.MapConfig[key] = value
	}
	return copyWorkspaceConfiguration(session.MapConfig)
}
