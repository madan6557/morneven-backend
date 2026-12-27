package storage

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/security"
)

type StoredObject struct {
	Data         []byte
	ContentType  string
	ContentLen   int64
	ETag         string
	LastModified *time.Time
}

type Service struct {
	Cfg           *config.Config
	mu            sync.Mutex
	s3Client      *s3.Client
	archiveClient *s3.Client
}

func NewService(cfg *config.Config) *Service {
	return &Service{Cfg: cfg}
}

func (s *Service) HasArchiveS3() bool {
	return s.Cfg.ArchiveS3Bucket != "" && s.Cfg.ArchiveS3AccessKey != "" && s.Cfg.ArchiveS3SecretKey != ""
}

func (s *Service) ResolveTarget(objectPath string) string {
	if IsArchiveObjectPath(objectPath) && s.HasArchiveS3() {
		return "archive-s3"
	}
	if IsBotWorkspaceObjectPath(objectPath) {
		return "local"
	}
	return s.Cfg.StorageDriver
}

func (s *Service) BuildReference(objectPath string) string {
	return strings.TrimRight(s.Cfg.LocalStorageBase, "/") + "/" + NormalizeObjectPath(objectPath)
}

func (s *Service) newS3Client(ctx context.Context, region, endpoint, accessKey, secretKey string, pathStyle bool) (*s3.Client, error) {
	if region == "" {
		region = "auto"
	}
	httpClient := &http.Client{
		Timeout: 60 * time.Second,
		Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			MaxIdleConns:        16,
			MaxIdleConnsPerHost: 16,
			IdleConnTimeout:     90 * time.Second,
		},
	}
	opts := []func(*awsconfig.LoadOptions) error{
		awsconfig.WithRegion(region),
		awsconfig.WithHTTPClient(httpClient),
	}
	if accessKey != "" && secretKey != "" {
		opts = append(opts, awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(accessKey, secretKey, "")))
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, err
	}
	return s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.UsePathStyle = pathStyle
		if endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
		}
	}), nil
}

func (s *Service) getS3(ctx context.Context, target string) (*s3.Client, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if target == "archive-s3" {
		if s.Cfg.ArchiveS3Bucket == "" {
			return nil, "", fmt.Errorf("ARCHIVE_S3_BUCKET_NAME required")
		}
		if s.archiveClient == nil {
			c, err := s.newS3Client(ctx, s.Cfg.ArchiveS3Region, s.Cfg.ArchiveS3Endpoint, s.Cfg.ArchiveS3AccessKey, s.Cfg.ArchiveS3SecretKey, s.Cfg.ArchiveS3PathStyle)
			if err != nil {
				return nil, "", err
			}
			s.archiveClient = c
		}
		return s.archiveClient, s.Cfg.ArchiveS3Bucket, nil
	}
	if s.Cfg.S3BucketName == "" {
		return nil, "", fmt.Errorf("S3_BUCKET_NAME required when STORAGE_DRIVER=s3")
	}
	if s.s3Client == nil {
		c, err := s.newS3Client(ctx, s.Cfg.S3Region, s.Cfg.S3Endpoint, s.Cfg.S3AccessKeyID, s.Cfg.S3SecretAccessKey, s.Cfg.S3ForcePathStyle)
		if err != nil {
			return nil, "", err
		}
		s.s3Client = c
	}
	return s.s3Client, s.Cfg.S3BucketName, nil
}

func (s *Service) localFullPath(objectPath string) (string, error) {
	norm := NormalizeObjectPath(objectPath)
	if !IsSafeObjectPath(norm) {
		return "", fmt.Errorf("invalid object path")
	}
	base, err := filepath.Abs(s.Cfg.LocalStoragePath)
	if err != nil {
		return "", err
	}
	full := filepath.Join(base, filepath.FromSlash(norm))
	rel, err := filepath.Rel(base, full)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("object path escapes storage root")
	}
	return full, nil
}

func (s *Service) Save(ctx context.Context, objectPath string, data []byte, contentType string) (string, error) {
	norm := NormalizeObjectPath(objectPath)
	if !IsSafeObjectPath(norm) {
		return "", fmt.Errorf("invalid object path")
	}
	target := s.ResolveTarget(norm)
	if target == "s3" || target == "archive-s3" {
		client, bucket, err := s.getS3(ctx, target)
		if err != nil {
			return "", err
		}
		_, err = client.PutObject(ctx, &s3.PutObjectInput{
			Bucket:      aws.String(bucket),
			Key:         aws.String(norm),
			Body:        bytes.NewReader(data),
			ContentType: aws.String(contentType),
		})
		if err != nil {
			return "", err
		}
		return s.BuildReference(norm), nil
	}
	full, err := s.localFullPath(norm)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		return "", err
	}
	return s.BuildReference(norm), nil
}

func (s *Service) Read(ctx context.Context, objectPath string) (*StoredObject, error) {
	norm := NormalizeObjectPath(objectPath)
	if !IsSafeObjectPath(norm) {
		return nil, fmt.Errorf("invalid object path")
	}
	target := s.ResolveTarget(norm)
	if target == "s3" || target == "archive-s3" {
		client, bucket, err := s.getS3(ctx, target)
		if err != nil {
			return nil, err
		}
		out, err := client.GetObject(ctx, &s3.GetObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(norm),
		})
		if err != nil {
			return nil, err
		}
		defer out.Body.Close()
		data, err := io.ReadAll(out.Body)
		if err != nil {
			return nil, err
		}
		var ct, etag string
		if out.ContentType != nil {
			ct = *out.ContentType
		}
		if out.ETag != nil {
			etag = *out.ETag
		}
		var cl int64 = int64(len(data))
		if out.ContentLength != nil {
			cl = *out.ContentLength
		}
		return &StoredObject{Data: data, ContentType: ct, ContentLen: cl, ETag: etag, LastModified: out.LastModified}, nil
	}
	full, err := s.localFullPath(norm)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return nil, err
	}
	mod := info.ModTime().UTC()
	return &StoredObject{Data: data, ContentLen: info.Size(), LastModified: &mod}, nil
}

func (s *Service) Delete(ctx context.Context, objectPath string) error {
	norm := NormalizeObjectPath(objectPath)
	if !IsSafeObjectPath(norm) {
		return nil
	}
	target := s.ResolveTarget(norm)
	if target == "s3" || target == "archive-s3" {
		client, bucket, err := s.getS3(ctx, target)
		if err != nil {
			return err
		}
		_, err = client.DeleteObject(ctx, &s3.DeleteObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(norm),
		})
		return err
	}
	full, err := s.localFullPath(norm)
	if err != nil {
		return err
	}
	if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Keep unused import check clean when proxy helper is referenced for future GCS HTTP transport.
var _ = security.ProxyHTTPClient
