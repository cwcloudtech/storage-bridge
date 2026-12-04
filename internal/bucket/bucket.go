// Package bucket is the S3-compatible object storage client (minio-go), the
// port of utils/minio.py. It reads the same BUCKET_* environment variables.
package bucket

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"storage-bridge/internal/utils"
)

// Config is the bucket configuration.
type Config struct {
	URL       string
	Region    string
	AccessKey string
	SecretKey string
	Name      string
	Folder    string
	TmpDir    string
}

// ConfigFromEnv reads BUCKET_URL, BUCKET_REGION, BUCKET_ACCESS_KEY,
// BUCKET_SECRET_KEY, BUCKET_NAME, BUCKET_FOLDER and BUCKET_TMP_DIR.
func ConfigFromEnv() Config {
	return Config{
		URL:       utils.GetEnv("BUCKET_URL", ""),
		Region:    utils.GetEnv("BUCKET_REGION", ""),
		AccessKey: utils.GetEnv("BUCKET_ACCESS_KEY", ""),
		SecretKey: utils.GetEnv("BUCKET_SECRET_KEY", ""),
		Name:      utils.GetEnv("BUCKET_NAME", ""),
		Folder:    utils.GetEnv("BUCKET_FOLDER", ""),
		TmpDir:    utils.GetEnv("BUCKET_TMP_DIR", "/tmp/bucket_files"),
	}
}

// Enabled is false when one of the connection settings is missing or
// "changeit" (the Python version then didn't build a client either).
func (c Config) Enabled() bool {
	for _, v := range []string{c.URL, c.Region, c.AccessKey, c.SecretKey, c.Name} {
		if utils.IsDisabled(v) {
			return false
		}
	}
	return true
}

// Endpoint splits BUCKET_URL into the host[:port] minio expects and whether
// TLS is used. Like the Python client, a bare host means HTTPS; an explicit
// http:// scheme is honoured.
func (c Config) Endpoint() (host string, secure bool) {
	u := strings.TrimSpace(c.URL)
	secure = true
	switch {
	case strings.HasPrefix(u, "https://"):
		u = strings.TrimPrefix(u, "https://")
	case strings.HasPrefix(u, "http://"):
		u, secure = strings.TrimPrefix(u, "http://"), false
	}
	return strings.TrimRight(u, "/"), secure
}

// Prefix is the folder to scan: BUCKET_FOLDER, where "YYYY-MM" means the
// current month ("2026-12/"). An empty / disabled folder scans the whole bucket.
func (c Config) Prefix(now time.Time) string {
	switch {
	case utils.IsDisabled(c.Folder):
		return ""
	case c.Folder == "YYYY-MM":
		return now.Format("2006-01") + "/"
	}
	return strings.TrimRight(c.Folder, "/") + "/"
}

// New builds the minio client.
func New(c Config) (*minio.Client, error) {
	host, secure := c.Endpoint()
	transport, err := minio.DefaultTransport(secure)
	if err != nil {
		return nil, err
	}
	return minio.New(host, &minio.Options{
		Creds:     credentials.NewStaticV4(c.AccessKey, c.SecretKey, ""),
		Secure:    secure,
		Region:    c.Region,
		Transport: otelhttp.NewTransport(transport, otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string { return "s3 " + r.Method })),
	})
}

// Object is a listed object.
type Object struct {
	Key  string
	Size int64
}

// List returns the objects under prefix (recursively), directory markers excluded.
func List(ctx context.Context, client *minio.Client, bucketName, prefix string) ([]Object, error) {
	var out []Object
	for o := range client.ListObjects(ctx, bucketName, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
		if o.Err != nil {
			return out, o.Err
		}
		if strings.HasSuffix(o.Key, "/") {
			continue
		}
		out = append(out, Object{Key: o.Key, Size: o.Size})
	}
	return out, nil
}

// Source lists and downloads the objects of one bucket.
type Source struct {
	Client *minio.Client
	Bucket string
}

// Exists tells whether the bucket exists.
func (s Source) Exists(ctx context.Context) (bool, error) {
	return s.Client.BucketExists(ctx, s.Bucket)
}

// List returns the objects under prefix.
func (s Source) List(ctx context.Context, prefix string) ([]Object, error) {
	return List(ctx, s.Client, s.Bucket, prefix)
}

// Download writes the object content to w.
func (s Source) Download(ctx context.Context, key string, w io.Writer) error {
	obj, err := s.Client.GetObject(ctx, s.Bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return err
	}
	defer obj.Close()
	_, err = io.Copy(w, obj)
	return err
}
