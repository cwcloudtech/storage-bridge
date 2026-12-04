// Package handlers holds the HTTP handlers. The health and manifest payloads
// are the same as the former Flask version.
package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"

	"go.opentelemetry.io/otel"

	"storage-bridge/internal/cid"
	"storage-bridge/internal/logger"
	"storage-bridge/internal/telemetry"
	"storage-bridge/internal/utils"
)

// Health is the /health payload.
type Health struct {
	Status string `json:"status"`
	Alive  bool   `json:"alive"`
}

// ManifestDoc documents manifest.json, written by ci/docker-deliver.sh; the
// endpoint answers the file as is.
type ManifestDoc struct {
	Version string `json:"version"`
	Sha     string `json:"sha"`
	Arch    string `json:"arch"`
}

// Failure is the error payload. On a 5xx the reason is generic (the real
// cause only goes to the logs and the Discord alert) and the cid allows to
// find it back.
type Failure struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
	Cid    string `json:"cid,omitempty"`
}

// WriteJSON writes a JSON body.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		status = http.StatusInternalServerError
		buf.Reset()
		buf.WriteString(`{"status":"error","reason":"Internal server error"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

// WriteError answers a failure; on a 5xx the cause is logged and notified
// with the cid, never returned.
func WriteError(w http.ResponseWriter, r *http.Request, status int, reason string, cause error) {
	id := cid.Get(r.Context())
	if status >= 500 {
		logger.Msg(r.Context(), "ERROR", fmt.Sprintf("[api] %d on %s %s: %v", status, r.Method, r.URL.Path, cause))
		reason = "Internal server error"
	}
	WriteJSON(w, status, Failure{Status: "error", Reason: reason, Cid: id})
}

// GetHealth is GET /health, /v1/health (with or without trailing slash).
func GetHealth(w http.ResponseWriter, r *http.Request) {
	_, s := otel.Tracer(telemetry.ServiceName).Start(r.Context(), "storage-bridge-health-route")
	defer s.End()
	WriteJSON(w, http.StatusOK, Health{Status: "ok", Alive: true})
}

// ManifestPath is MANIFEST_FILE_PATH (/app/manifest.json in the image).
func ManifestPath() string { return utils.GetEnv("MANIFEST_FILE_PATH", "manifest.json") }

// Manifest is GET /manifest, /v1/manifest (with or without trailing slash).
func Manifest(w http.ResponseWriter, r *http.Request) {
	_, s := otel.Tracer(telemetry.ServiceName).Start(r.Context(), "storage-bridge-manifest-route")
	defer s.End()
	data, err := os.ReadFile(ManifestPath())
	if err != nil {
		WriteError(w, r, http.StatusInternalServerError, "", err)
		return
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		WriteError(w, r, http.StatusInternalServerError, "", fmt.Errorf("invalid manifest: %w", err))
		return
	}
	WriteJSON(w, http.StatusOK, m)
}

// NotFound is the 404 payload.
func NotFound(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusNotFound, "Not Found", nil)
}

// MethodNotAllowed is the 405 payload.
func MethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusMethodNotAllowed, "Method Not Allowed", nil)
}
