package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/malikharman0823/veracity-maps/models"
)

func workspaceConfigurationRequest(t *testing.T, serverURL, method, sid, body string) (int, map[string]interface{}) {
	t.Helper()
	req, err := http.NewRequest(method, serverURL+"/api/workspace", bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Session-ID", sid)
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var result map[string]interface{}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, result
}

func TestTemporaryWorkspaceConfigurationMergesAndRemainsSessionScoped(t *testing.T) {
	server, repo, _ := standaloneServer(t)
	a, b := repo.CreateSession().ID, repo.CreateSession().ID
	if err := repo.InsertDataset(a, &models.Dataset{ID: "ds_plan", Filename: "plan.png"}); err != nil {
		t.Fatal(err)
	}
	code, result := workspaceConfigurationRequest(t, server.URL, http.MethodPatch, a,
		`{"configuration":{"name":"Site survey","primary_dataset_id":"ds_plan","members":["ds_plan"],"camera":{"center":[77,28],"zoom":17},"layer_order":["vector","raster","base"]}}`)
	if code != http.StatusOK {
		t.Fatalf("patch status=%d result=%v", code, result)
	}
	code, result = workspaceConfigurationRequest(t, server.URL, http.MethodPatch, a, `{"configuration":{"active_view":"map"}}`)
	if code != http.StatusOK {
		t.Fatalf("partial patch status=%d result=%v", code, result)
	}
	_, result = workspaceConfigurationRequest(t, server.URL, http.MethodGet, a, "")
	configuration := result["data"].(map[string]interface{})["configuration"].(map[string]interface{})
	if configuration["name"] != "Site survey" || configuration["primary_dataset_id"] != "ds_plan" {
		t.Fatalf("partial update lost saved configuration: %v", configuration)
	}
	if configuration["camera"].(map[string]interface{})["zoom"] != float64(17) {
		t.Fatal("camera not restored")
	}
	_, result = workspaceConfigurationRequest(t, server.URL, http.MethodGet, b, "")
	configuration = result["data"].(map[string]interface{})["configuration"].(map[string]interface{})
	if configuration["name"] == "Site survey" || configuration["primary_dataset_id"] == "ds_plan" {
		t.Fatal("configuration leaked into another workspace")
	}
}

func TestTemporaryWorkspaceConfigurationRejectsInvalidOrForeignState(t *testing.T) {
	server, repo, _ := standaloneServer(t)
	sid, other := repo.CreateSession().ID, repo.CreateSession().ID
	if err := repo.InsertDataset(other, &models.Dataset{ID: "ds_other", Filename: "other.png"}); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{"configuration":{"owner_user_id":"someone"}}`,
		`{"configuration":{"name":42}}`,
		`{"configuration":{"primary_dataset_id":"ds_other"}}`,
		`{"configuration":{"members":["ds_other"]}}`,
		`{"configuration":{"camera":{"center":[200,28]}}}`,
		`{"configuration":{"camera":{"zoom":"close"}}}`,
		`{"configuration":{"layer_order":["raster","raster"]}}`,
		`{"configuration":{"active_view":"profile"}}`,
		`{"configuration":null}`, `{"configuration":{}} {}`,
	} {
		code, _ := workspaceConfigurationRequest(t, server.URL, http.MethodPatch, sid, body)
		if code != http.StatusBadRequest {
			t.Errorf("invalid configuration status=%d body=%s", code, body)
		}
	}
}

func TestTemporaryWorkspaceConfigurationCannotReopenClearedWorkspace(t *testing.T) {
	server, repo, _ := standaloneServer(t)
	sid := repo.CreateSession().ID
	code, _ := workspaceConfigurationRequest(t, server.URL, http.MethodDelete, sid, "")
	if code != http.StatusOK {
		t.Fatalf("clear=%d", code)
	}
	code, _ = workspaceConfigurationRequest(t, server.URL, http.MethodGet, sid, "")
	if code != http.StatusNotFound {
		t.Fatalf("cleared configuration status=%d", code)
	}
}

func TestLegacyMapConfigurationRouteCannotBypassValidation(t *testing.T) {
	server, repo, _ := standaloneServer(t)
	sid := repo.CreateSession().ID
	req, _ := http.NewRequest(http.MethodPut, server.URL+"/sessions/"+sid+"/map-config", bytes.NewBufferString(`{"owner_user_id":"forged"}`))
	req.Header.Set("X-Session-ID", sid)
	response, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusGone {
		t.Fatalf("legacy unsafe configuration status=%d", response.StatusCode)
	}
	_, result := workspaceConfigurationRequest(t, server.URL, http.MethodGet, sid, "")
	if _, exists := result["data"].(map[string]interface{})["configuration"].(map[string]interface{})["owner_user_id"]; exists {
		t.Fatal("retired configuration wrote account state")
	}
}
