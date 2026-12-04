// Package bridge is the port of utils/bridge.py: every WAIT_TIME seconds, list
// the bucket folder and copy every file which isn't in the Redis cache yet to
// the Google Drive folder. Every scan gets its own correlation id (cid) and
// trace span; every file its own child span.
package bridge

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"storage-bridge/internal/bucket"
	"storage-bridge/internal/cid"
	"storage-bridge/internal/logger"
	"storage-bridge/internal/metrics"
	"storage-bridge/internal/telemetry"
)

// Source is the object storage side.
type Source interface {
	List(ctx context.Context, prefix string) ([]bucket.Object, error)
	Download(ctx context.Context, key string, w io.Writer) error
}

// Target is the Google Drive side.
type Target interface {
	Upload(ctx context.Context, filename string, content io.Reader) (string, error)
}

// Store is the already-uploaded cache (Redis).
type Store interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string) error
}

// Bridge copies the bucket files to Drive.
type Bridge struct {
	Source Source
	Target Target
	Store  Store
	Prefix func(time.Time) string
	TmpDir string
	Wait   time.Duration
}

func tracer() trace.Tracer { return otel.Tracer(telemetry.ServiceName) }

// Run scans until ctx is done.
func (b *Bridge) Run(ctx context.Context) {
	for {
		b.Scan(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(b.Wait):
		}
	}
}

// Result sums up a scan.
type Result struct {
	Listed, Uploaded, Skipped, Failed int
}

// Scan lists the folder once and uploads the new files.
func (b *Bridge) Scan(ctx context.Context) Result {
	ctx = cid.With(ctx, cid.New())
	prefix := b.Prefix(time.Now())
	ctx, span := tracer().Start(ctx, "storage-bridge-scan", trace.WithAttributes(attribute.String("bucket.prefix", prefix)))
	defer span.End()

	var res Result
	logger.Msg(ctx, "INFO", fmt.Sprintf("[bridge] listing bucket content: folder = %q", prefix))
	objects, err := b.Source.List(ctx, prefix)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "list failed")
		logger.Msg(ctx, "ERROR", fmt.Sprintf("[bridge] unable to list the bucket folder %q: %v", prefix, err))
		metrics.ScanDone(ctx, "error")
		return res
	}
	res.Listed = len(objects)
	for _, o := range objects {
		if ctx.Err() != nil {
			break
		}
		switch b.process(ctx, o) {
		case outcomeUploaded:
			res.Uploaded++
		case outcomeSkipped:
			res.Skipped++
		default:
			res.Failed++
		}
	}
	span.SetAttributes(
		attribute.Int("files.listed", res.Listed),
		attribute.Int("files.uploaded", res.Uploaded),
		attribute.Int("files.skipped", res.Skipped),
		attribute.Int("files.failed", res.Failed),
	)
	status := "ok"
	if res.Failed > 0 {
		status = "error"
		span.SetStatus(codes.Error, fmt.Sprintf("%d file(s) failed", res.Failed))
	}
	metrics.ScanDone(ctx, status)
	logger.Quiet(ctx, "INFO", "[bridge] scan done", "listed", res.Listed, "uploaded", res.Uploaded, "skipped", res.Skipped, "failed", res.Failed)
	return res
}

type outcome int

const (
	outcomeFailed outcome = iota
	outcomeUploaded
	outcomeSkipped
)

func (b *Bridge) process(ctx context.Context, o bucket.Object) outcome {
	filename := path.Base(o.Key)
	ctx, span := tracer().Start(ctx, "storage-bridge-file", trace.WithAttributes(
		attribute.String("file.key", o.Key), attribute.Int64("file.size", o.Size)))
	defer span.End()

	fail := func(step string, err error) outcome {
		span.RecordError(err)
		span.SetStatus(codes.Error, step+" failed")
		metrics.UploadError(ctx, step)
		logger.Msg(ctx, "ERROR", fmt.Sprintf("[bridge] %s of the file %s failed: %v", step, o.Key, err))
		return outcomeFailed
	}

	fid, err := b.Store.Get(ctx, filename)
	if err != nil {
		return fail("cache", err)
	}
	if fid != "" {
		metrics.FileSkipped(ctx)
		logger.Msg(ctx, "DEBUG", fmt.Sprintf("[bridge] file %s already uploaded (fid = %s)", filename, fid))
		return outcomeSkipped
	}

	logger.Quiet(ctx, "INFO", fmt.Sprintf("[bridge] processing file %s", o.Key))
	if err := os.MkdirAll(b.TmpDir, 0o700); err != nil {
		return fail("download", err)
	}
	tmp, err := os.CreateTemp(b.TmpDir, "*-"+filepath.Base(filename))
	if err != nil {
		return fail("download", err)
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	if err := b.Source.Download(ctx, o.Key, tmp); err != nil {
		return fail("download", err)
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return fail("download", err)
	}

	fid, err = b.Target.Upload(ctx, filename, tmp)
	if err != nil {
		return fail("upload", err)
	}
	span.SetAttributes(attribute.String("drive.file_id", fid))
	metrics.FileUploaded(ctx)
	if err := b.Store.Set(ctx, filename, fid); err != nil {
		// uploaded but not cached: it would be uploaded again on the next scan
		return fail("cache", err)
	}
	logger.Msg(ctx, "INFO", fmt.Sprintf("[bridge] file %s uploaded to Google Drive (fid = %s)", o.Key, fid))
	return outcomeUploaded
}
