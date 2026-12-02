package services

import (
	"context"
	"errors"

	"github.com/malikharman0823/veracity-maps/models"
)

var ErrWorkspaceBusy = errors.New("workspace still has queued or running processing")

func referencesWorkspace(value interface{}, scope, layerIDs map[string]bool) bool {
	switch value := value.(type) {
	case string:
		return scope[value] || layerIDs[value]
	case []interface{}:
		for _, item := range value {
			if referencesWorkspace(item, scope, layerIDs) {
				return true
			}
		}
	case []string:
		for _, id := range value {
			if scope[id] || layerIDs[id] {
				return true
			}
		}
	case map[string]interface{}:
		for _, item := range value {
			if referencesWorkspace(item, scope, layerIDs) {
				return true
			}
		}
	}
	return false
}

// WithIdleWorkspace keeps workers from starting while an idle workspace is
// reclaimed. A cancelled job is busy until its runner has actually returned.
func (s *ProcessingService) WithIdleWorkspace(
	loadScope func() (scope, layerIDs map[string]bool, err error),
	clear func(scope map[string]bool, jobs []*models.ProcessingJob) error,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	scope, layerIDs, err := loadScope()
	if err != nil {
		return err
	}
	return s.withIdleSources(scope, layerIDs, func(jobs []*models.ProcessingJob) error {
		return clear(scope, jobs)
	})
}

// WithIdleDataset holds the processing lock until source deletion finishes.
func (s *ProcessingService) WithIdleDataset(datasetID string, layerIDs map[string]bool, remove func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	scope := make(map[string]bool)
	if datasetID != "" {
		scope[datasetID] = true
	}
	return s.withIdleSources(scope, layerIDs, func(_ []*models.ProcessingJob) error {
		return remove()
	})
}

// withIdleSources requires the processing lock.
func (s *ProcessingService) withIdleSources(scope, layerIDs map[string]bool, run func([]*models.ProcessingJob) error) error {
	jobs, err := s.procRepo.ListJobs(context.Background(), "", "", 0)
	if err != nil {
		return err
	}
	var owned []*models.ProcessingJob
	for _, job := range jobs {
		belongs := scope[job.SessionID]
		if job.SessionID == "" {
			belongs = scope[job.MapID] || scope[job.ProjectID]
		}
		matches := belongs || scope[job.MapID] || scope[job.ProjectID] || referencesWorkspace(job.InputConfig, scope, layerIDs)
		for _, input := range job.Inputs {
			matches = matches || scope[input.DatasetID] || layerIDs[input.LayerID]
		}
		if !matches {
			continue
		}
		_, active := s.activeCancels[job.JobID]
		terminal := job.Status == models.JobStatusCompleted || job.Status == models.JobStatusFailed || job.Status == models.JobStatusCancelled
		if active || s.pendingTasks[job.JobID] || !terminal {
			return ErrWorkspaceBusy
		}
		if belongs {
			owned = append(owned, job)
		}
	}
	return run(owned)
}
