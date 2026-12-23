package handlers

import (
	"net/http"
	"reflect"

	"storage-bridge/internal/cid"
	"storage-bridge/internal/openapi"
)

// DocsRoutes are the documentation routes, left out of the spec.
var DocsRoutes = map[string]bool{"/": true, "/openapi.json": true, "/favicon.ico": true, "/favicon.png": true}

// CIDParam / CIDHeader document the correlation id handled by the cid middleware.
var (
	CIDParam  = openapi.Param{Name: cid.Header, Description: "Optional correlation id, generated when absent and echoed in the response"}
	CIDHeader = map[string]openapi.Header{cid.Header: {Description: "Correlation id of the request (also in the logs, traces and Discord alerts)", Schema: &openapi.Schema{Type: "string"}}}
)

// PromText documents the Prometheus text exposition.
type PromText string

// Paths returns every variant of a route (with and without /v1, with and
// without trailing slash), like the Flask routes.
func Paths(route string) []string {
	return []string{route, route + "/", "/v1" + route, "/v1" + route + "/"}
}

// EndpointDocs maps "METHOD /route" to its tag and bodies; every route is
// listed (a test checks it).
func EndpointDocs() map[string]openapi.EndpointDoc {
	health := openapi.EndpointDoc{Tag: "Health", Summary: "Healthcheck", Answer: reflect.TypeFor[Health](), AnswerDescription: "The API is alive"}
	manifest := openapi.EndpointDoc{
		Tag:                "Manifest",
		Summary:            "Version of the deployed image",
		Answer:             reflect.TypeFor[ManifestDoc](),
		AnswerDescription:  "The manifest.json content (version, sha, arch)",
		Failure:            reflect.TypeFor[Failure](),
		FailureDescription: "The manifest file can't be read (generic reason + cid)",
		FailureStatus:      "500",
	}
	prom := openapi.EndpointDoc{
		Tag:               "Metrics",
		Summary:           "Prometheus metrics",
		Answer:            reflect.TypeFor[PromText](),
		AnswerDescription: "Prometheus text exposition: HTTP requests, bucket scans, uploaded / skipped files, errors, last scan time, Go runtime",
		AnswerContentType: "text/plain",
	}
	docs := map[string]openapi.EndpointDoc{
		"GET /metrics":    prom,
		"GET /v1/metrics": prom,
	}
	for _, p := range Paths("/health") {
		docs["GET "+p] = health
	}
	for _, p := range Paths("/manifest") {
		docs["GET "+p] = manifest
	}
	return docs
}

// NewOpenAPIHandler serves the spec, generated once at startup.
func NewOpenAPIHandler(spec openapi.Spec) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { WriteJSON(w, http.StatusOK, spec) }
}

const swaggerUIPage = `<!doctype html>
<html>
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Storage bridge API - Swagger UI</title>
  <link rel="icon" type="image/png" href="/favicon.png" />
  <link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css" />
  <style>
    /* Swagger UI limits every field to 175px on a narrow window. */
    .swagger-ui .filter .operation-filter-input { max-width: none }
  </style>
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script>
    // Keeps the endpoints whose section, method, path or summary has every word, whatever
    // the case. A word of one or two letters is only looked for at the beginning of the
    // others: "ai" finds the AI section, not the emails.
    const opsFilter = (sections, phrase) => {
      const words = phrase.toLowerCase().split(/\s+/).filter(Boolean);
      const has = (text, word) => word.length > 2
        ? text.includes(word)
        : text.split(/[^\p{L}\p{N}]+/u).some((w) => w.startsWith(word));
      return sections
        .map((section, name) => section.update("operations", (operations) => operations.filter((o) => {
          const text = [name, o.get("method"), o.get("path"), o.getIn(["operation", "summary"])].join(" ").toLowerCase();
          return words.every((word) => has(text, word));
        })))
        .filter((section) => section.get("operations").size > 0);
    };
    window.onload = () => {
      window.ui = SwaggerUIBundle({
        url: "/openapi.json",
        dom_id: "#swagger-ui",
        filter: true,
        plugins: [{ fn: { opsFilter } }],
        onComplete: () => {
          const search = document.querySelector(".operation-filter-input");
          if (search) search.placeholder = "Filter by section or endpoint";
        },
      });
    };
  </script>
</body>
</html>
`

// SwaggerUI serves the Swagger UI page (GET /) pointed at /openapi.json.
func SwaggerUI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(swaggerUIPage))
}
