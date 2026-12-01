package terrain

import (
	"errors"
	"net/http"

	"github.com/malikharman0823/veracity-maps/gis"
	"github.com/malikharman0823/veracity-maps/models"
)

func writeTerrainError(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	var tvErr *gis.TerrainValidationError
	if errors.As(err, &tvErr) {
		models.WriteError(w, http.StatusBadRequest, tvErr.Code, tvErr.Message, nil, &tvErr.Field)
		return
	}
	var valErr *models.ValidationError
	if errors.As(err, &valErr) {
		models.WriteError(w, http.StatusBadRequest, valErr.Code, valErr.Message, nil, &valErr.Field)
		return
	}
	switch {
	case errors.Is(err, models.ErrNotFound):
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", err.Error(), nil, nil)
	case errors.Is(err, models.ErrMapAccessDenied):
		models.WriteError(w, http.StatusForbidden, "ACCESS_DENIED", err.Error(), nil, nil)
	default:
		models.WriteError(w, http.StatusBadRequest, "TERRAIN_PROCESSING_ERROR", err.Error(), nil, nil)
	}
}
