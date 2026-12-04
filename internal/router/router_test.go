package router

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"storage-bridge/internal/handlers"
	"storage-bridge/internal/metrics"
	"storage-bridge/internal/telemetry"
)

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	m, err := metrics.Setup(context.Background(), telemetry.Config{Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(New(m.Handler, "test"))
	t.Cleanup(srv.Close)
	return srv
}

func get(t *testing.T, url string, header ...string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if len(header) == 2 {
		req.Header.Set(header[0], header[1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestHealthPayloadOnEveryRoute(t *testing.T) {
	srv := newServer(t)
	for _, p := range []string{"/health", "/health/", "/v1/health", "/v1/health/"} {
		resp, body := get(t, srv.URL+p)
		if resp.StatusCode != 200 || strings.TrimSpace(body) != `{"status":"ok","alive":true}` {
			t.Errorf("%s: %d %s", p, resp.StatusCode, body)
		}
	}
}

func TestManifestOnEveryRoute(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.json")
	_ = os.WriteFile(path, []byte(`{"version":"2.0.0", "sha":"abc1234", "arch":"x86"}`), 0o600)
	t.Setenv("MANIFEST_FILE_PATH", path)
	srv := newServer(t)
	for _, p := range []string{"/manifest", "/manifest/", "/v1/manifest", "/v1/manifest/"} {
		resp, body := get(t, srv.URL+p)
		var m map[string]string
		_ = json.Unmarshal([]byte(body), &m)
		if resp.StatusCode != 200 || m["version"] != "2.0.0" || m["sha"] != "abc1234" || m["arch"] != "x86" {
			t.Errorf("%s: %d %s", p, resp.StatusCode, body)
		}
	}
}

func TestManifestErrorIsGenericWithCid(t *testing.T) {
	t.Setenv("MANIFEST_FILE_PATH", filepath.Join(t.TempDir(), "missing.json"))
	srv := newServer(t)
	resp, body := get(t, srv.URL+"/v1/manifest")
	var f handlers.Failure
	_ = json.Unmarshal([]byte(body), &f)
	if resp.StatusCode != 500 || f.Reason != "Internal server error" || f.Cid == "" || f.Cid != resp.Header.Get("X-Cid") {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
}

func TestCid(t *testing.T) {
	srv := newServer(t)
	resp, _ := get(t, srv.URL+"/v1/health", "X-Cid", "my-cid")
	if resp.Header.Get("X-Cid") != "my-cid" {
		t.Errorf("the caller's cid must be echoed, got %q", resp.Header.Get("X-Cid"))
	}
	resp, _ = get(t, srv.URL+"/v1/health")
	if len(resp.Header.Get("X-Cid")) != 32 {
		t.Errorf("a cid must be generated, got %q", resp.Header.Get("X-Cid"))
	}
}

func TestPrometheusMetrics(t *testing.T) {
	srv := newServer(t)
	get(t, srv.URL+"/v1/health")
	metrics.ScanDone(context.Background(), "ok")
	metrics.FileUploaded(context.Background())
	for _, p := range []string{"/metrics", "/v1/metrics"} {
		resp, body := get(t, srv.URL+p)
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d", p, resp.StatusCode)
		}
		for _, name := range []string{
			`http_server_requests_total{`, `route="/v1/health"`, "http_server_request_duration_seconds_bucket",
			`storage_bridge_scans_total{`, "storage_bridge_files_uploaded_total", "storage_bridge_last_scan_timestamp_seconds", "go_goroutines",
		} {
			if !strings.Contains(body, name) {
				t.Errorf("%s: missing %s", p, name)
			}
		}
	}
}

func TestSwaggerAndOpenAPI(t *testing.T) {
	srv := newServer(t)
	resp, body := get(t, srv.URL+"/")
	if resp.StatusCode != 200 || !strings.Contains(body, "swagger-ui") {
		t.Fatalf("/: %d", resp.StatusCode)
	}
	_, body = get(t, srv.URL+"/openapi.json")
	var spec struct {
		Paths map[string]map[string]struct {
			Tags      []string `json:"tags"`
			Responses map[string]struct {
				Content map[string]any `json:"content"`
			} `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal([]byte(body), &spec); err != nil {
		t.Fatal(err)
	}
	docs := handlers.EndpointDocs()
	for path, item := range spec.Paths {
		for method, op := range item {
			if _, ok := docs[strings.ToUpper(method)+" "+path]; !ok {
				t.Errorf("%s %s is not documented in handlers.EndpointDocs", method, path)
			}
			if len(op.Responses["200"].Content) == 0 {
				t.Errorf("%s %s has no documented payload", method, path)
			}
		}
	}
	if len(spec.Paths) != len(docs) {
		t.Errorf("%d documented paths, %d routes", len(docs), len(spec.Paths))
	}
}

func TestFavicon(t *testing.T) {
	srv := newServer(t)
	for _, p := range []string{"/favicon.ico", "/favicon.png"} {
		resp, body := get(t, srv.URL+p)
		if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || !strings.HasPrefix(body, "\x89PNG") {
			t.Errorf("%s: %d %s", p, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
	}
	if _, body := get(t, srv.URL+"/"); !strings.Contains(body, `rel="icon" type="image/png" href="/favicon.png"`) {
		t.Error("the Swagger UI page doesn't link the favicon")
	}
}
