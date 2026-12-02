package repository

import (
	"fmt"
	"sync"
	"testing"

	"github.com/malikharman0823/veracity-maps/models"
)

func TestWorkspaceConfigurationSnapshotsCannotMutateLiveState(t *testing.T) {
	repo := NewSessionRepository()
	sid := repo.CreateSession().ID
	patch := map[string]interface{}{"camera": map[string]interface{}{"zoom": float64(15)}}
	result, err := repo.PatchWorkspaceConfiguration(sid, patch)
	if err != nil {
		t.Fatal(err)
	}
	patch["camera"].(map[string]interface{})["zoom"] = float64(3)
	result["camera"].(map[string]interface{})["zoom"] = float64(4)
	stored, err := repo.WorkspaceConfiguration(sid)
	if err != nil {
		t.Fatal(err)
	}
	if stored["camera"].(map[string]interface{})["zoom"] != float64(15) {
		t.Fatal("caller changed live workspace state")
	}
}

func TestWorkspaceConfigurationConcurrentPartialUpdatesPreserveBothFields(t *testing.T) {
	repo := NewSessionRepository()
	sid := repo.CreateSession().ID
	var workers sync.WaitGroup
	workers.Add(2)
	go func() {
		defer workers.Done()
		for i := 0; i < 50; i++ {
			if _, err := repo.PatchWorkspaceConfiguration(sid, map[string]interface{}{"name": fmt.Sprintf("Map %d", i)}); err != nil {
				t.Error(err)
			}
		}
	}()
	go func() {
		defer workers.Done()
		for i := 0; i < 50; i++ {
			if _, err := repo.PatchWorkspaceConfiguration(sid, map[string]interface{}{"camera": map[string]interface{}{"zoom": float64(i)}}); err != nil {
				t.Error(err)
			}
		}
	}()
	workers.Wait()
	stored, err := repo.WorkspaceConfiguration(sid)
	if err != nil {
		t.Fatal(err)
	}
	if stored["name"] != "Map 49" || stored["camera"].(map[string]interface{})["zoom"] != float64(49) {
		t.Fatalf("lost partial update: %v", stored)
	}
}

func TestDeletingDatasetPrunesTemporaryMapReferences(t *testing.T) {
	repo := NewSessionRepository()
	sid := repo.CreateSession().ID
	for _, id := range []string{"ds_remove", "ds_keep"} {
		if err := repo.InsertDataset(sid, &models.Dataset{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	_, err := repo.PatchWorkspaceConfiguration(sid, map[string]interface{}{"primary_dataset_id": "ds_remove", "members": []interface{}{"ds_remove", "ds_keep"}, "camera": map[string]interface{}{"zoom": float64(15)}})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteDataset(sid, "ds_remove"); err != nil {
		t.Fatal(err)
	}
	stored, err := repo.WorkspaceConfiguration(sid)
	if err != nil {
		t.Fatal(err)
	}
	if stored["primary_dataset_id"] != "" || stored["camera"] != nil {
		t.Fatalf("stale active dataset or camera: %v", stored)
	}
	members := stored["members"].([]interface{})
	if len(members) != 1 || members[0] != "ds_keep" {
		t.Fatalf("stale members: %v", members)
	}
}
