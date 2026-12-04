package bucket

import (
	"testing"
	"time"
)

func TestPrefix(t *testing.T) {
	now := time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)
	for folder, want := range map[string]string{
		"YYYY-MM": "2026-03/", "invoices": "invoices/", "invoices/": "invoices/", "": "", "changeit": "", "none": "",
	} {
		if got := (Config{Folder: folder}).Prefix(now); got != want {
			t.Errorf("Prefix(%q) = %q, want %q", folder, got, want)
		}
	}
}

func TestEndpoint(t *testing.T) {
	for url, want := range map[string]struct {
		host   string
		secure bool
	}{
		"s3.fr-par.scw.cloud":          {"s3.fr-par.scw.cloud", true},
		"https://s3.fr-par.scw.cloud/": {"s3.fr-par.scw.cloud", true},
		"http://minio:9000":            {"minio:9000", false},
	} {
		host, secure := (Config{URL: url}).Endpoint()
		if host != want.host || secure != want.secure {
			t.Errorf("Endpoint(%q) = %q %v", url, host, secure)
		}
	}
}

func TestEnabled(t *testing.T) {
	c := Config{URL: "u", Region: "r", AccessKey: "a", SecretKey: "s", Name: "n"}
	if !c.Enabled() {
		t.Fatal("expected enabled")
	}
	c.SecretKey = "changeit"
	if c.Enabled() {
		t.Fatal("changeit must disable the bucket")
	}
}
