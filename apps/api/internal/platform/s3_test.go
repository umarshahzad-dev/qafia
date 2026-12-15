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
}
