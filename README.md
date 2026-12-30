# storage-bridge

This project aims to download documents from object storages such as S3 buckets and upload them into Google Drive.

![logo](./img/logo.png)

Since the `2.0.0` version, storage-bridge is written in Go (it was previously a Python/Flask app). The environment variables, the healthcheck and manifest endpoints and their payloads and the Redis cache didn't change, so upgrading is transparent.

## Git repositories

* Main repo: https://gitness.cwcloud.tech/oss/storage-bridge
* Github mirror: https://github.com/comworkio/storage-bridge.git
* Gitlab mirror: https://gitlab.com/cwcloudtech/storage-bridge.git

## Image on the dockerhub

The image is available and versioned here: https://hub.docker.com/r/comworkio/storage-bridge

Only x86/amd64 images are built, tagged `latest`, `<version>` (i.e. `2.0.0`, see the [`VERSION`](./VERSION) file), `latest-x86`, `<version>-x86` and `<version>-x86-<commit sha>`.

## How it works

Every `WAIT_TIME` seconds, storage-bridge lists the files of the `BUCKET_FOLDER` folder of the bucket (recursively) and uploads each file which wasn't uploaded yet into the Google Drive folder. The uploaded files are kept in Redis (key: the file name, value: the Google Drive file id) during `REDIS_TTL` seconds. A file which failed to upload isn't cached, so it's retried on the next scan.

## Getting started

```shell
cp .env.dist .env # replace the environment values in this file
docker compose -f docker-compose-local.yml up --force-recreate
```

And if you want to change the Go sources, don't forget to rebuild:

```shell
docker compose -f docker-compose-local.yml up --force-recreate --build
```

Run the unit tests:

```shell
go test ./...
# or with docker
./ci/test.sh
```

For generating a Google drive API key:
* [Enable this API](https://console.cloud.google.com/flows/enableapi?apiid=drive.googleapis.com)
* [Go to credentials](https://console.cloud.google.com/apis/credentials)
* Click Create Credentials > Service Account

The result should be like:
![sa](./img/sa.png)

* Create a key, choose the JSON format and encode the content in base64 (`base64 -w0 key.json`)
![json_key](./img/json_key.png)

* Copy-paste the base64 content in the `GOOGLE_SA_B64` environment variable

* Create a folder on drive and share it with the service account (as editor):

![share](./img/share.png)

Copy-paste the folder id into the `GOOGLE_DRIVE_FOLDER_ID` environment variable

## Environment variables

* `LOG_LEVEL`: log level (`DEBUG`, `INFO`, `WARN`, `ERROR`), also the minimum level of the Slack / Discord notifications
* `LOG_FORMAT` (optional): `json` (default) or `text`
* `DISCORD_TRIGGER`: enable/disable the notifications (`on` or `off`)
* `DISCORD_TOKEN`: discord webhook token (the part after `https://discord.com/api/webhooks/`)
* `DISCORD_TOKEN_PUBLIC` (optional): a second discord webhook token for the public notifications
* `DISCORD_USERNAME`: discord username
* `SLACK_TRIGGER`: enable/disable the notifications (`on` or `off`)
* `SLACK_CHANNEL`: slack channel (i.e: `#storage-bridge`)
* `SLACK_TOKEN`: slack token
* `SLACK_TOKEN_PUBLIC` (optional): a second slack token for the public notifications
* `SLACK_USERNAME`: slack username
* `SLACK_EMOJI`: slack avatar based on an existing emoji (i.e: `:drive:`)
* `WAIT_TIME`: wait time between two scans in seconds (i.e: `3600` for one hour)
* `STORAGE_BRIDGE_VERSION`: the deployed version (displayed in the deployment notification)
* `BUCKET_URL`: object storage's endpoint (`host[:port]`, HTTPS by default, prefix it with `http://` to disable TLS)
* `BUCKET_REGION`: object storage's region code
* `BUCKET_ACCESS_KEY`: object storage's access key
* `BUCKET_SECRET_KEY`: object storage's secret key
* `BUCKET_NAME`: bucket name
* `BUCKET_FOLDER`: bucket folder (it can be dynamic such as `YYYY-MM` for searching the current month folder `2023-01`; empty to scan the whole bucket)
* `BUCKET_TMP_DIR`: directory where the files are downloaded before being uploaded (default: `/tmp/bucket_files`)
* `GOOGLE_SA_B64`: google service account JSON key encoded in base64
* `GOOGLE_DRIVE_FOLDER_ID`: id of google drive target folder
* `REDIS_HOST`: redis host (redis is used to keep in cache the files that were already uploaded)
* `REDIS_PORT`: redis port (i.e: `6379`)
* `REDIS_TTL`: redis retention time in seconds (i.e: `2678400` for 31 days)
* `LISTEN_ADDR` / `LISTEN_PORT` (optional): HTTP listening address and port (default: `0.0.0.0:8080`)
* `MANIFEST_FILE_PATH` (optional): path of the manifest file (default in the image: `/app/manifest.json`)

The Discord and Slack notifications are independent: with a `DISCORD_TOKEN` and a `SLACK_TOKEN`, each one goes to both. They are sent when `DISCORD_TRIGGER` (or `SLACK_TRIGGER`) is `on` and the level is at least `LOG_LEVEL`: deployment, bucket listing, uploaded files, warnings and errors (with the correlation id).

### OpenTelemetry (optional)

Logs, traces and metrics can be sent to an OpenTelemetry collector:

* `OTEL_COLLECTOR_ENDPOINT`: the collector endpoint (`host:port` or URL, i.e: `otel-collector:4317`); disabled when empty
* `OTEL_COLLECTOR_PROTO`: `otlp/grpc` (default) or `otlp/http`
* `OTEL_COLLECTOR_TLS_CHECK`: `true` to use TLS (default: `false`)
* `OTEL_COLLECTOR_USERNAME` and `OTEL_COLLECTOR_PASSWORD` (optional): basic authentication
* `OTEL_COLLECTOR_AUTH_HEADER` (optional): raw `Authorization` header value (i.e: `Bearer xxx`)

Each bucket scan is a trace (`storage-bridge-scan`) with a span per file (`storage-bridge-file`) and the S3 / Google Drive HTTP calls as children.

## Correlation id

Every HTTP response carries an `X-Cid` header (the caller's one when it's provided, a generated one otherwise). Every bucket scan also gets its own correlation id. It's added to every log line (`cid` field, with `trace_id` and `span_id`) and to the Discord / Slack notifications. On a 5xx error, the API only returns a generic reason with the `cid`, so you can find the real cause in the logs.

## Restful API

The Swagger UI is served on the root endpoint (`http://localhost:8080/`) and the OpenAPI document on `/openapi.json`.

### Healthcheck

```shell
$ curl localhost:8080/v1/health
{"status":"ok","alive":true}
```

Also available on `/health`, `/health/` and `/v1/health/`.

### Manifests

```shell
$ curl localhost:8080/v1/manifest
{"arch":"x86","sha":"1c7cb1f","version":"2.0.0"}
```

Also available on `/manifest`, `/manifest/` and `/v1/manifest/`.

### Prometheus metrics

```shell
curl localhost:8080/v1/metrics
```

Also available on `/metrics`. Besides the Go runtime and process metrics:

* `http_server_requests_total{route,method,status}` and `http_server_request_duration_seconds{route,method,status}`
* `storage_bridge_scans_total{status}`: bucket scans (`ok` or `error`)
* `storage_bridge_files_uploaded_total`: files uploaded to Google Drive
* `storage_bridge_files_skipped_total`: files skipped because already uploaded
* `storage_bridge_upload_errors_total{step}`: failures per step (`download`, `upload`, `cache`)
* `storage_bridge_last_scan_timestamp_seconds`: unix time of the last finished scan
