// storage-bridge copies the documents of an object storage bucket (S3,
// minio...) into a Google Drive folder, and serves its healthcheck, manifest,
// Prometheus metrics and OpenAPI documentation over HTTP.
package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"storage-bridge/internal/bridge"
	"storage-bridge/internal/bucket"
	"storage-bridge/internal/cache"
	"storage-bridge/internal/cid"
	"storage-bridge/internal/drive"
	"storage-bridge/internal/logger"
	"storage-bridge/internal/metrics"
	"storage-bridge/internal/router"
	"storage-bridge/internal/telemetry"
	"storage-bridge/internal/utils"
)

//go:embed VERSION
var embeddedVersion string

// version is the semver of the build (VERSION file).
func version() string { return strings.TrimSpace(embeddedVersion) }

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg := telemetry.ConfigFromEnv(version())
	shutdownTelemetry, err := telemetry.Setup(ctx, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	m, err := metrics.Setup(ctx, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	go startBridge(ctx)

	addr := net.JoinHostPort(utils.GetEnv("LISTEN_ADDR", "0.0.0.0"), utils.GetEnv("LISTEN_PORT", "8080"))
	srv := &http.Server{
		Addr:              addr,
		Handler:           router.New(m.Handler, version()),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
		_ = m.Shutdown(sctx)
		_ = shutdownTelemetry(sctx)
	}()

	logger.Quiet(ctx, "INFO", fmt.Sprintf("[main] storage-bridge %s listening on %s", version(), addr))
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Msg(ctx, "ERROR", fmt.Sprintf("[main] server error: %v", err))
		os.Exit(1)
	}
}

// startBridge checks the configuration like the Python version did: when the
// bucket or Google Drive isn't configured (or the bucket doesn't exist) it
// warns and stops, while the API keeps serving.
func startBridge(ctx context.Context) {
	ctx = cid.With(ctx, cid.New())
	logger.Msg(ctx, "INFO", fmt.Sprintf("[storage-bridge] deployment of version %s !", utils.GetEnv("STORAGE_BRIDGE_VERSION", version())))

	bcfg := bucket.ConfigFromEnv()
	if !bcfg.Enabled() {
		logger.Msg(ctx, "WARN", "[storage-bridge] unable to connect to the bucket... check the environment variables")
		return
	}
	client, err := bucket.New(bcfg)
	if err != nil {
		logger.Msg(ctx, "WARN", fmt.Sprintf("[storage-bridge] unable to connect to the bucket... check the environment variables (%v)", err))
		return
	}

	dcfg := drive.ConfigFromEnv()
	if !dcfg.Enabled() {
		logger.Msg(ctx, "WARN", "[storage-bridge] unable to connect to google drive... check the environment variables")
		return
	}
	target, err := drive.New(ctx, dcfg)
	if err != nil {
		logger.Msg(ctx, "WARN", fmt.Sprintf("[storage-bridge] unable to connect to google drive... check the environment variables (%v)", err))
		return
	}

	source := bucket.Source{Client: client, Bucket: bcfg.Name}
	exists, err := source.Exists(ctx)
	if err != nil {
		logger.Msg(ctx, "WARN", fmt.Sprintf("[storage-bridge] unable to check the bucket %s: %v", bcfg.Name, err))
		return
	}
	if !exists {
		logger.Msg(ctx, "WARN", fmt.Sprintf("[storage-bridge] the bucket %s doesn't exists", bcfg.Name))
		return
	}

	store := cache.FromEnv()
	defer store.Close()

	b := &bridge.Bridge{
		Source: source,
		Target: target,
		Store:  store,
		Prefix: bcfg.Prefix,
		TmpDir: bcfg.TmpDir,
		Wait:   time.Duration(utils.GetEnvInt("WAIT_TIME", 3600)) * time.Second,
	}
	b.Run(ctx)
}
