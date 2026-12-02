package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/repository"
)

func validateTemporaryConfiguration(configuration map[string]interface{}) error {
	for key, value := range configuration {
		switch key {
		case "name":
			name, ok := value.(string)
			if !ok || strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 200 {
				return fmt.Errorf("name must contain 1 to 200 characters")
			}
		case "primary_dataset_id":
			if _, ok := value.(string); !ok {
				return fmt.Errorf("primary_dataset_id must be a string")
			}
		case "members", "layer_order":
			items, ok := value.([]interface{})
			if !ok {
				return fmt.Errorf("%s must be an array", key)
			}
			seen := make(map[string]bool)
			for _, item := range items {
				id, ok := item.(string)
				if !ok || id == "" || seen[id] {
					return fmt.Errorf("%s must contain unique strings", key)
				}
				if key == "layer_order" && id != "vector" && id != "raster" && id != "base" {
					return fmt.Errorf("unsupported layer category")
				}
				seen[id] = true
			}
		case "active_view":
			if value != "map" && value != "database" && value != "records" {
				return fmt.Errorf("unsupported active_view")
			}
		case "camera":
			if value == nil {
				continue
			}
			camera, ok := value.(map[string]interface{})
			if !ok {
				return fmt.Errorf("camera must be an object or null")
			}
			for name, raw := range camera {
				if name == "center" {
					center, ok := raw.([]interface{})
					if !ok || len(center) != 2 {
						return fmt.Errorf("camera center must be [longitude, latitude]")
					}
					lng, okLng := center[0].(float64)
					lat, okLat := center[1].(float64)
					if !okLng || !okLat || lng < -180 || lng > 180 || lat < -90 || lat > 90 {
						return fmt.Errorf("camera center is out of range")
					}
					continue
				}
				number, ok := raw.(float64)
				if !ok {
					return fmt.Errorf("camera %s must be numeric", name)
				}
				switch name {
				case "longitude":
					if number < -180 || number > 180 {
						return fmt.Errorf("camera longitude is out of range")
					}
				case "latitude":
					if number < -90 || number > 90 {
						return fmt.Errorf("camera latitude is out of range")
					}
				case "zoom":
					if number < -2 || number > 30 {
						return fmt.Errorf("camera zoom is out of range")
					}
				case "pitch":
					if number < 0 || number > 85 {
						return fmt.Errorf("camera pitch is out of range")
					}
				case "bearing":
				default:
					return fmt.Errorf("unsupported camera field %q", name)
				}
			}
		default:
			return fmt.Errorf("unsupported workspace configuration field %q", key)
		}
	}
	return nil
}

func (rt *Router) workspaceConfiguration(w http.ResponseWriter, r *http.Request) {
	sid := GetSessionID(r)
	configuration, err := rt.repo.WorkspaceConfiguration(sid)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Workspace is missing or expired", nil, nil)
		return
	}
	if r.Method == http.MethodPatch {
		var payload struct {
			Configuration map[string]interface{} `json:"configuration"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&payload); err != nil || payload.Configuration == nil {
			models.WriteError(w, http.StatusBadRequest, "INVALID_CONFIGURATION", "A configuration object is required (maximum 64 KiB)", nil, nil)
			return
		}
		var extra interface{}
		if err := decoder.Decode(&extra); err != io.EOF {
			models.WriteError(w, http.StatusBadRequest, "INVALID_CONFIGURATION", "Expected one configuration object", nil, nil)
			return
		}
		if err := validateTemporaryConfiguration(payload.Configuration); err != nil {
			models.WriteError(w, http.StatusBadRequest, "INVALID_CONFIGURATION", err.Error(), nil, nil)
			return
		}
		configuration, err = rt.repo.PatchWorkspaceConfiguration(sid, payload.Configuration)
		if err != nil {
			if errors.Is(err, repository.ErrDatasetNotFound) {
				models.WriteError(w, http.StatusBadRequest, "INVALID_CONFIGURATION", "Referenced datasets must belong to this temporary workspace", nil, nil)
			} else {
				models.WriteError(w, http.StatusInternalServerError, "CONFIGURATION_FAILED", "Unable to update workspace configuration", nil, nil)
			}
			return
		}
	}
	models.WriteJSON(w, http.StatusOK, map[string]interface{}{"session_id": sid, "configuration": configuration})
}
