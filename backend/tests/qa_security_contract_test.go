package tests

import (
	"bytes"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestQA_RouterAliasesMethodsAndMalformedInputs(t *testing.T) {
	server, _, _, _ := setupPersonalMapTestServer(t)
	client := &http.Client{Timeout: 15 * time.Second}

	// 1. Health endpoint aliases (/health, /api/health, /api/v1/health)
	for _, p := range []string{"/health", "/api/health", "/api/v1/health"} {
		resp, err := client.Get(server.URL + p)
		if err != nil {
			t.Fatalf("GET %s failed: %v", p, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s expected 200, got %d", p, resp.StatusCode)
		}
	}

	// 2. Unsupported methods on /api/health and /api/auth/login must not invoke unintended handlers
	for _, tc := range []struct {
		method string
		path   string
	}{
		{"POST", "/api/health"},
		{"DELETE", "/api/health"},
		{"GET", "/api/auth/login"},
		{"DELETE", "/api/auth/login"},
		{"GET", "/api/unknown-qa-route"},
	} {
		req, _ := http.NewRequest(tc.method, server.URL+tc.path, nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", tc.method, tc.path, err)
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			t.Errorf("%s %s unexpectedly returned 200 OK", tc.method, tc.path)
		}
	}

	// 3. Invalid JSON / empty body on auth & processing must return 400 without stack traces
	for _, p := range []string{"/api/auth/login", "/api/processing/validate"} {
		resp, err := client.Post(server.URL+p, "application/json", strings.NewReader("{bad-json"))
		if err != nil {
			t.Fatalf("POST %s failed: %v", p, err)
		}
		var raw bytes.Buffer
		_, _ = raw.ReadFrom(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("POST %s invalid JSON expected 400/401, got %d", p, resp.StatusCode)
		}
		if strings.Contains(raw.String(), "goroutine ") || strings.Contains(raw.String(), "panic") {
			t.Errorf("POST %s leaked stack trace: %s", p, raw.String())
		}
	}
}

func TestQA_SecurityAuthIDORInjectionAndCORS(t *testing.T) {
	server, _, _, _ := setupPersonalMapTestServer(t)
	client := &http.Client{Timeout: 20 * time.Second}

	aliceToken, _ := registerAndLoginUser(t, server.URL, "alice-sec-qa@example.com", "Alice Sec")
	bobToken, _ := registerAndLoginUser(t, server.URL, "bob-sec-qa@example.com", "Bob Sec")

	// Session for Alice & Bob
	_, aSessBody := doGISRequest(t, client, "POST", server.URL+"/api/sessions", aliceToken, "", nil)
	var aSess struct {
		Data struct {
			SessionID string `json:"session_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(aSessBody, &aSess)

	_, bSessBody := doGISRequest(t, client, "POST", server.URL+"/api/sessions", bobToken, "", nil)
	var bSess struct {
		Data struct {
			SessionID string `json:"session_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(bSessBody, &bSess)

	// 1. Unauthenticated requests to protected routes must return 401
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/maps"},
		{"POST", "/api/maps"},
		{"GET", "/api/projects"},
		{"GET", "/api/workspaces/map_fake/records"},
		{"POST", "/api/processing/execute"},
		{"POST", "/api/terrain/inspect"},
	} {
		req, _ := http.NewRequest(tc.method, server.URL+tc.path, nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", tc.method, tc.path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("unauthenticated %s %s expected 401, got %d", tc.method, tc.path, resp.StatusCode)
		}
	}

	// 2. Alice creates private map + vector layer; Bob must be denied (IDOR check)
	_, mBody := doGISRequest(t, client, "POST", server.URL+"/api/maps", aliceToken, aSess.Data.SessionID, map[string]interface{}{
		"name": "Alice Private Sec Map",
	})
	var mData struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(mBody, &mData)
	aliceMapID := mData.Data.ID

	_, lBody := doGISRequest(t, client, "POST", server.URL+"/api/maps/"+aliceMapID+"/layers", aliceToken, aSess.Data.SessionID, map[string]interface{}{
		"layer_name": "Secret Layer", "layer_type": "vector", "geometry_type": "Polygon",
	})
	var lData struct {
		Data struct {
			LayerID string `json:"layer_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(lBody, &lData)
	aliceLayerID := lData.Data.LayerID

	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/maps/" + aliceMapID},
		{"DELETE", "/api/maps/" + aliceMapID},
		{"GET", "/api/workspaces/" + aliceMapID + "/records"},
		{"GET", "/api/layers/" + aliceLayerID + "/features"},
		{"DELETE", "/api/layers/" + aliceLayerID},
	} {
		resp, _ := doGISRequest(t, client, tc.method, server.URL+tc.path, bobToken, bSess.Data.SessionID, nil)
		if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusNotFound {
			t.Errorf("IDOR: Bob %s %s expected 403/404, got %d", tc.method, tc.path, resp.StatusCode)
		}
	}

	// 3. SQL injection payload in login & search must never return 500 or leak SQL
	sqliResp, sqliBody := doGISRequest(t, client, "POST", server.URL+"/api/auth/login", "", "", map[string]interface{}{
		"email": "' OR 1=1 --", "password": "x",
	})
	if sqliResp.StatusCode == http.StatusOK || sqliResp.StatusCode >= 500 {
		t.Errorf("SQLi login attempt returned unexpected status %d: %s", sqliResp.StatusCode, string(sqliBody))
	}
	if strings.Contains(strings.ToLower(string(sqliBody)), "sql") && strings.Contains(strings.ToLower(string(sqliBody)), "syntax") {
		t.Errorf("SQL error details leaked: %s", string(sqliBody))
	}

	// 4. Disallowed CORS origin preflight must not echo Access-Control-Allow-Origin: https://evil.example.com
	corsReq, _ := http.NewRequest("OPTIONS", server.URL+"/api/health", nil)
	corsReq.Header.Set("Origin", "https://evil.example.com")
	corsReq.Header.Set("Access-Control-Request-Method", "GET")
	corsResp, err := client.Do(corsReq)
	if err != nil {
		t.Fatalf("CORS OPTIONS failed: %v", err)
	}
	corsResp.Body.Close()
	if got := corsResp.Header.Get("Access-Control-Allow-Origin"); got == "https://evil.example.com" {
		t.Errorf("CORS allowed untrusted origin %q", got)
	}

	// 5. Allowed local dev CORS origin must receive Access-Control-Allow-Origin and credentials header
	devCorsReq, _ := http.NewRequest("OPTIONS", server.URL+"/api/health", nil)
	devCorsReq.Header.Set("Origin", "http://localhost:5173")
	devCorsReq.Header.Set("Access-Control-Request-Method", "GET")
	devCorsResp, err := client.Do(devCorsReq)
	if err != nil {
		t.Fatalf("Dev CORS OPTIONS failed: %v", err)
	}
	devCorsResp.Body.Close()
	if got := devCorsResp.Header.Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Errorf("CORS expected http://localhost:5173, got %q", got)
	}
	if got := devCorsResp.Header.Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Errorf("CORS expected Allow-Credentials=true for allowed origin, got %q", got)
	}
}

func TestQA_PerformanceBaseline(t *testing.T) {
	server, _, _, _ := setupPersonalMapTestServer(t)
	client := &http.Client{Timeout: 15 * time.Second}
	aliceToken, _ := registerAndLoginUser(t, server.URL, "alice-perf-qa@example.com", "Alice Perf")

	measure := func(name string, n int, fn func() int) {
		latencies := make([]float64, 0, n)
		errorsCount := 0
		for i := 0; i < n; i++ {
			t0 := time.Now()
			code := fn()
			ms := float64(time.Since(t0).Microseconds()) / 1000.0
			latencies = append(latencies, ms)
			if code >= 400 {
				errorsCount++
			}
		}
		sort.Float64s(latencies)
		p50 := latencies[len(latencies)/2]
		p95 := latencies[(len(latencies)*95)/100]
		maxV := latencies[len(latencies)-1]
		t.Logf("PERF_METRIC name=%s n=%d errors=%d p50_ms=%.2f p95_ms=%.2f max_ms=%.2f", name, n, errorsCount, p50, p95, maxV)
		if errorsCount > 0 {
			t.Errorf("%s had %d error responses", name, errorsCount)
		}
	}

	measure("GET_/api/health", 30, func() int {
		r, err := client.Get(server.URL + "/api/health")
		if err != nil {
			return 500
		}
		r.Body.Close()
		return r.StatusCode
	})
	measure("GET_/api/maps", 30, func() int {
		r, _ := doGISRequest(t, client, "GET", server.URL+"/api/maps", aliceToken, "", nil)
		return r.StatusCode
	})
}
