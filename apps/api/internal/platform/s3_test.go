package platform

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestAWSS3Client(t *testing.T) {
	var (
		gotMethod string
		gotPath   string
		gotRange  string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotRange = r.Header.Get("Range")

		switch r.Method {
		case http.MethodGet:
			w.Header().Set("Content-Length", "4")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("RIFF"))
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	cfg := Config{
		S3Endpoint:  srv.URL,
		S3Region:    "us-east-1",
		S3Bucket:    "qafia-media",
		S3AccessKey: "minioadmin",
		S3SecretKey: "minioadmin",
	}

	client, err := NewS3Client(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewS3Client: %v", err)
	}

	t.Run("PresignPutObject uses path-style URL", func(t *testing.T) {
		rawURL, presignErr := client.PresignPutObject(context.Background(), "avatars/user-1.webp", "image/webp", 1024, 5*time.Minute)
		if presignErr != nil {
			t.Fatalf("PresignPutObject: %v", presignErr)
		}
		parsed, parseErr := url.Parse(rawURL)
		if parseErr != nil {
			t.Fatalf("parse presigned url: %v", parseErr)
		}
		if !strings.HasPrefix(parsed.Path, "/qafia-media/avatars/user-1.webp") {
			t.Fatalf("expected path-style URL path /qafia-media/avatars/user-1.webp, got %q", parsed.Path)
		}
		if !strings.Contains(rawURL, "X-Amz-Signature") {
			t.Fatalf("expected signed query params in %q", rawURL)
		}
	})

	t.Run("GetObjectRange sends Range bytes=0-511", func(t *testing.T) {
		data, getErr := client.GetObjectRange(context.Background(), "avatars/user-1.webp", 0, 511)
		if getErr != nil {
			t.Fatalf("GetObjectRange: %v", getErr)
		}
		if gotMethod != http.MethodGet || gotPath != "/qafia-media/avatars/user-1.webp" {
			t.Fatalf("unexpected request %s %s", gotMethod, gotPath)
		}
		if gotRange != "bytes=0-511" {
			t.Fatalf("Range header = %q, want bytes=0-511", gotRange)
		}
		if string(data) != "RIFF" {
			t.Fatalf("data = %q, want RIFF", string(data))
		}
	})

	t.Run("DeleteObject sends DELETE", func(t *testing.T) {
		if delErr := client.DeleteObject(context.Background(), "avatars/user-1.webp"); delErr != nil {
			t.Fatalf("DeleteObject: %v", delErr)
		}
		if gotMethod != http.MethodDelete || gotPath != "/qafia-media/avatars/user-1.webp" {
			t.Fatalf("unexpected request %s %s", gotMethod, gotPath)
		}
	})

	t.Run("S3PresignEndpoint overrides presign host while keeping S3Endpoint for Get/Delete", func(t *testing.T) {
		presignCfg := Config{
			S3Endpoint:        srv.URL,
			S3PresignEndpoint: "http://localhost:9000",
			S3Region:          "us-east-1",
			S3Bucket:          "qafia-media",
			S3AccessKey:       "minioadmin",
			S3SecretKey:       "minioadmin",
		}
		splitClient, splitErr := NewS3Client(context.Background(), presignCfg)
		if splitErr != nil {
			t.Fatalf("NewS3Client split endpoints: %v", splitErr)
		}

		rawURL, presignErr := splitClient.PresignPutObject(context.Background(), "users/u1/avatar/m1.png", "image/png", 512, 5*time.Minute)
		if presignErr != nil {
			t.Fatalf("PresignPutObject: %v", presignErr)
		}
		parsed, parseErr := url.Parse(rawURL)
		if parseErr != nil {
			t.Fatalf("parse presigned url: %v", parseErr)
		}
		if parsed.Scheme != "http" || parsed.Host != "localhost:9000" {
			t.Fatalf("presigned host = %s://%s, want http://localhost:9000", parsed.Scheme, parsed.Host)
		}
		if !strings.HasPrefix(parsed.Path, "/qafia-media/users/u1/avatar/m1.png") {
			t.Fatalf("presigned path = %q, want path-style prefix", parsed.Path)
		}

		gotMethod = ""
		gotPath = ""
		if _, getErr := splitClient.GetObjectRange(context.Background(), "users/u1/avatar/m1.png", 0, 511); getErr != nil {
			t.Fatalf("GetObjectRange on internal S3Endpoint: %v", getErr)
		}
		if gotMethod != http.MethodGet || gotPath != "/qafia-media/users/u1/avatar/m1.png" {
			t.Fatalf("unexpected GetObjectRange request %s %s", gotMethod, gotPath)
		}
	})

	t.Run("IsS3NotFound detects S3 404 responses", func(t *testing.T) {
		missingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><Error><Code>NoSuchKey</Code></Error>`))
		}))
		defer missingSrv.Close()

		missingClient, mcErr := NewS3Client(context.Background(), Config{
			S3Endpoint:  missingSrv.URL,
			S3Region:    "us-east-1",
			S3Bucket:    "qafia-media",
			S3AccessKey: "minioadmin",
			S3SecretKey: "minioadmin",
		})
		if mcErr != nil {
			t.Fatalf("NewS3Client missingSrv: %v", mcErr)
		}
		_, getErr := missingClient.GetObjectRange(context.Background(), "missing.png", 0, 511)
		if !IsS3NotFound(getErr) {
			t.Fatalf("expected IsS3NotFound=true for 404 error, got false (%v)", getErr)
		}
	})
}
