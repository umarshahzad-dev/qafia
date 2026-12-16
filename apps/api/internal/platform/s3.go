package platform

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// S3Client abstracts object storage operations needed for media upload and validation.
type S3Client interface {
	PresignPutObject(ctx context.Context, key, contentType string, sizeBytes int64, expires time.Duration) (string, error)
	GetObjectRange(ctx context.Context, key string, start, end int64) ([]byte, error)
	DeleteObject(ctx context.Context, key string) error
}

// AWSS3Client implements S3Client using aws-sdk-go-v2 (supporting S3, R2, and MinIO).
type AWSS3Client struct {
	bucket    string
	client    *s3.Client
	presigner *s3.PresignClient
}

// NewS3Client constructs an AWSS3Client from Config.
// When S3Endpoint is set (e.g., MinIO/R2), path-style addressing is enabled.
func NewS3Client(ctx context.Context, cfg Config) (*AWSS3Client, error) {
	loadOpts := []func(*awsconfig.LoadOptions) error{
		awsconfig.WithRegion(cfg.S3Region),
	}
	if cfg.S3AccessKey != "" || cfg.S3SecretKey != "" {
		loadOpts = append(loadOpts, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(cfg.S3AccessKey, cfg.S3SecretKey, ""),
		))
	}

	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, loadOpts...)
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}

	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		if cfg.S3Endpoint != "" {
			o.BaseEndpoint = aws.String(cfg.S3Endpoint)
			o.UsePathStyle = true
		}
	})

	presignClient := client
	if cfg.S3PresignEndpoint != "" && cfg.S3PresignEndpoint != cfg.S3Endpoint {
		presignClient = s3.NewFromConfig(awsCfg, func(o *s3.Options) {
			o.BaseEndpoint = aws.String(cfg.S3PresignEndpoint)
			o.UsePathStyle = true
		})
	}

	return &AWSS3Client{
		bucket:    cfg.S3Bucket,
		client:    client,
		presigner: s3.NewPresignClient(presignClient),
	}, nil
}

// PresignPutObject creates a time-limited presigned HTTP PUT URL for direct client uploads.
func (c *AWSS3Client) PresignPutObject(
	ctx context.Context,
	key, contentType string,
	sizeBytes int64,
	expires time.Duration,
) (string, error) {
	input := &s3.PutObjectInput{
		Bucket:        aws.String(c.bucket),
		Key:           aws.String(key),
		ContentType:   aws.String(contentType),
		ContentLength: aws.Int64(sizeBytes),
	}
	req, err := c.presigner.PresignPutObject(ctx, input, s3.WithPresignExpires(expires))
	if err != nil {
		return "", fmt.Errorf("presign put object %q: %w", key, err)
	}
	return req.URL, nil
}

// GetObjectRange fetches an inclusive byte range [start, end] (e.g., 0..511 for magic-byte sniffing).
func (c *AWSS3Client) GetObjectRange(ctx context.Context, key string, start, end int64) ([]byte, error) {
	byteRange := fmt.Sprintf("bytes=%d-%d", start, end)
	out, err := c.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
		Range:  aws.String(byteRange),
	})
	if err != nil {
		return nil, fmt.Errorf("get object range %q (%s): %w", key, byteRange, err)
	}
	defer func() {
		_ = out.Body.Close()
	}()

	data, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, fmt.Errorf("read object range %q: %w", key, err)
	}
	return data, nil
}

// DeleteObject removes an object from the configured bucket.
func (c *AWSS3Client) DeleteObject(ctx context.Context, key string) error {
	_, err := c.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("delete object %q: %w", key, err)
	}
	return nil
}

// IsS3NotFound reports whether err represents a missing S3 object (NoSuchKey / 404).
func IsS3NotFound(err error) bool {
	if err == nil {
		return false
	}
	var noSuchKey *s3types.NoSuchKey
	if errors.As(err, &noSuchKey) {
		return true
	}
	var apiErr interface{ ErrorCode() string }
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "NoSuchKey", "NotFound":
			return true
		}
	}
	var respErr interface{ HTTPStatusCode() int }
	if errors.As(err, &respErr) && respErr.HTTPStatusCode() == http.StatusNotFound {
		return true
	}
	return false
}
