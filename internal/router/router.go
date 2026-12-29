// Package router wires the chi routes:
//
//	GET /                                        Swagger UI
//	GET /openapi.json                            OpenAPI document (generated from this router)
//	GET /favicon.ico, /favicon.png               documentation pages icon
//	GET /health, /health/, /v1/health, /v1/health/          healthcheck (same payload as before)
//	GET /manifest, /manifest/, /v1/manifest, /v1/manifest/  manifest.json
//	GET /metrics, /v1/metrics                    Prometheus metrics
//
// Every response carries the X-Cid correlation id.
package router

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/trace"

	"storage-bridge/internal/cid"
	"storage-bridge/internal/handlers"
	"storage-bridge/internal/metrics"
	"storage-bridge/internal/openapi"
)

// New builds the HTTP handler. prom serves the Prometheus exposition.
func New(prom http.Handler, version string) http.Handler {
	r := chi.NewRouter()
	r.Use(cid.Middleware, metrics.Middleware, recoverer, spanName)

	for _, p := range handlers.Paths("/health") {
		r.Get(p, handlers.GetHealth)
	}
	for _, p := range handlers.Paths("/manifest") {
		r.Get(p, handlers.Manifest)
	}
	r.Get("/metrics", prom.ServeHTTP)
	r.Get("/v1/metrics", prom.ServeHTTP)

	r.NotFound(handlers.NotFound)
	r.MethodNotAllowed(handlers.MethodNotAllowed)

	spec := openapi.Generate(r, openapi.Info{
		Title:       "Storage bridge API",
		Version:     version,
		Description: "Copies the files of an object storage bucket (S3, minio...) into a Google Drive folder. This API exposes its healthcheck, version and metrics.",
	}, handlers.EndpointDocs(), handlers.DocsRoutes, []openapi.Param{handlers.CIDParam}, handlers.CIDHeader)

	r.Get("/openapi.json", handlers.NewOpenAPIHandler(spec))
	r.Get("/", handlers.SwaggerUI)
	r.Get("/favicon.ico", handlers.Favicon)
	r.Get("/favicon.png", handlers.Favicon)

	// otelhttp is applied outermost so the server span wraps the whole request.
	// The server name is fixed: by default it is the Host header, a series of the
	// metrics for each value a client sends.
	return otelhttp.NewHandler(r, "storage-bridge", otelhttp.WithServerName("storage-bridge"))
}

// recoverer turns a panic into a generic 500 (the cause is logged and
// notified with the cid, never returned).
func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				handlers.WriteError(w, req, http.StatusInternalServerError, "", errors.New(fmt.Sprint(rec)))
			}
		}()
		next.ServeHTTP(w, req)
	})
}

// spanName renames the otelhttp server span "METHOD /route" once chi
// resolved the route.
func spanName(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		next.ServeHTTP(w, req)
		if route := metrics.Route(req); route != "none" {
			trace.SpanFromContext(req.Context()).SetName(req.Method + " " + route)
		}
	})
}
