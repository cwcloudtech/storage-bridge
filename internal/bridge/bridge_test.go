package bridge

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"storage-bridge/internal/bucket"
)

type fakeSource struct {
	objects []bucket.Object
	content map[string]string
}

func (f *fakeSource) List(context.Context, string) ([]bucket.Object, error) { return f.objects, nil }
func (f *fakeSource) Download(_ context.Context, key string, w io.Writer) error {
	_, err := io.WriteString(w, f.content[key])
	return err
}

type fakeTarget struct {
	uploaded map[string]string
	fail     map[string]bool
}

func (f *fakeTarget) Upload(_ context.Context, name string, r io.Reader) (string, error) {
	if f.fail[name] {
		return "", errors.New("drive is down")
	}
	var b bytes.Buffer
	_, _ = io.Copy(&b, r)
	f.uploaded[name] = b.String()
	return "fid-" + name, nil
}

type fakeStore map[string]string

func (f fakeStore) Get(_ context.Context, k string) (string, error) { return f[k], nil }
func (f fakeStore) Set(_ context.Context, k, v string) error        { f[k] = v; return nil }

func TestScan(t *testing.T) {
	src := &fakeSource{
		objects: []bucket.Object{{Key: "2026-12/a.pdf"}, {Key: "2026-12/b.pdf"}, {Key: "2026-12/sub/c.pdf"}},
		content: map[string]string{"2026-12/a.pdf": "A", "2026-12/b.pdf": "B", "2026-12/sub/c.pdf": "C"},
	}
	target := &fakeTarget{uploaded: map[string]string{}, fail: map[string]bool{"c.pdf": true}}
	store := fakeStore{"b.pdf": "already"}
	b := &Bridge{Source: src, Target: target, Store: store, TmpDir: t.TempDir(),
		Prefix: func(time.Time) string { return "2026-12/" }}

	res := b.Scan(context.Background())
	if res != (Result{Listed: 3, Uploaded: 1, Skipped: 1, Failed: 1}) {
		t.Fatalf("unexpected result %+v", res)
	}
	// the cache key is the file name (same as the Python version), the value the Drive id
	if store["a.pdf"] != "fid-a.pdf" || target.uploaded["a.pdf"] != "A" {
		t.Fatalf("a.pdf not uploaded / cached: %v %v", store, target.uploaded)
	}
	if _, ok := store["c.pdf"]; ok {
		t.Fatal("a failed upload must not be cached, so it's retried on the next scan")
	}
	if _, ok := target.uploaded["b.pdf"]; ok {
		t.Fatal("a cached file must not be uploaded again")
	}

	// next scan: c.pdf is retried
	target.fail = nil
	res = b.Scan(context.Background())
	if res.Uploaded != 1 || res.Skipped != 2 || store["c.pdf"] != "fid-c.pdf" {
		t.Fatalf("retry failed: %+v %v", res, store)
	}
}
