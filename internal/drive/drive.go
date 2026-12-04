// Package drive uploads files to a Google Drive folder with a service account
// (GOOGLE_SA_B64: the base64 of the JSON key, GOOGLE_DRIVE_FOLDER_ID: the
// target folder shared with the service account), port of utils/drive.py.
package drive

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	gdrive "google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"

	"storage-bridge/internal/utils"
)

// DefaultMimeType is used when the extension says nothing (the Python
// version always uploaded application/pdf).
const DefaultMimeType = "application/pdf"

// Config is the Google Drive configuration.
type Config struct {
	ServiceAccountB64 string
	FolderID          string
}

// ConfigFromEnv reads GOOGLE_SA_B64 and GOOGLE_DRIVE_FOLDER_ID.
func ConfigFromEnv() Config {
	return Config{
		ServiceAccountB64: utils.GetEnv("GOOGLE_SA_B64", ""),
		FolderID:          utils.GetEnv("GOOGLE_DRIVE_FOLDER_ID", ""),
	}
}

// Enabled is false when a setting is missing or "changeit".
func (c Config) Enabled() bool {
	return utils.IsEnabled(c.ServiceAccountB64) && utils.IsEnabled(c.FolderID)
}

// Client uploads into the configured folder.
type Client struct {
	svc      *gdrive.Service
	folderID string
}

// New decodes the service account and builds the Drive client.
func New(ctx context.Context, c Config) (*Client, error) {
	sa, err := base64.StdEncoding.DecodeString(strings.TrimSpace(c.ServiceAccountB64))
	if err != nil {
		return nil, fmt.Errorf("GOOGLE_SA_B64 is not valid base64: %w", err)
	}
	jwt, err := google.JWTConfigFromJSON(sa, gdrive.DriveScope)
	if err != nil {
		return nil, fmt.Errorf("GOOGLE_SA_B64 is not a service account key: %w", err)
	}
	base := &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport,
		otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string { return "google " + r.Method + " " + r.URL.Host }))}
	httpClient := jwt.Client(context.WithValue(context.WithoutCancel(ctx), oauth2.HTTPClient, base))
	svc, err := gdrive.NewService(ctx, option.WithHTTPClient(httpClient))
	if err != nil {
		return nil, err
	}
	return &Client{svc: svc, folderID: c.FolderID}, nil
}

// MimeType guesses the mime type from the file extension.
func MimeType(filename string) string {
	if t := mime.TypeByExtension(strings.ToLower(filepath.Ext(filename))); t != "" {
		return t
	}
	return DefaultMimeType
}

// Upload creates the file in the folder and returns its Drive id.
func (c *Client) Upload(ctx context.Context, filename string, content io.Reader) (string, error) {
	f, err := c.svc.Files.Create(&gdrive.File{Name: filename, Parents: []string{c.folderID}}).
		Media(content, googleapi.ContentType(MimeType(filename))).
		SupportsAllDrives(true).
		Fields("id").
		Context(ctx).
		Do()
	if err != nil {
		return "", err
	}
	return f.Id, nil
}
