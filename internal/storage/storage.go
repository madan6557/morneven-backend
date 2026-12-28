package storage

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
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

type ObjectEntry struct {
	ObjectPath   string
	Size         int64
	LastModified *time.Time
}

func (s *Service) listS3Bucket(ctx context.Context, target string) ([]ObjectEntry, error) {
	client, bucket, err := s.getS3(ctx, target)
	if err != nil {
		return nil, err
	}
	entries := []ObjectEntry{}
	var token *string
	for {
		out, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:            aws.String(bucket),
			ContinuationToken: token,
		})
		if err != nil {
			return nil, err
		}
		for _, obj := range out.Contents {
			if obj.Key == nil {
				continue
			}
			norm := NormalizeObjectPath(*obj.Key)
			if norm == "" || !IsSafeObjectPath(norm) {
				continue
			}
			var sz int64
			if obj.Size != nil {
				sz = *obj.Size
			}
			var mod *time.Time
			if obj.LastModified != nil {
				t := obj.LastModified.UTC()
				mod = &t
			}
			entries = append(entries, ObjectEntry{
				ObjectPath:   norm,
				Size:         sz,
				LastModified: mod,
			})
		}
		if out.IsTruncated == nil || !*out.IsTruncated || out.NextContinuationToken == nil {
			break
		}
		token = out.NextContinuationToken
	}
	return entries, nil
}

func (s *Service) listLocalObjects() ([]ObjectEntry, error) {
	base, err := filepath.Abs(s.Cfg.LocalStoragePath)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(base); err != nil {
		if os.IsNotExist(err) {
			return []ObjectEntry{}, nil
		}
		return nil, err
	}
	entries := []ObjectEntry{}
	err = filepath.WalkDir(base, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, relErr := filepath.Rel(base, path)
		if relErr != nil {
			return nil
		}
		norm := NormalizeObjectPath(filepath.ToSlash(rel))
		if !IsSafeObjectPath(norm) {
			return nil
		}
		if !IsReadableObjectPath(norm) && !IsArchiveObjectPath(norm) && !IsBotWorkspaceObjectPath(norm) {
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil {
			return nil
		}
		mod := info.ModTime().UTC()
		entries = append(entries, ObjectEntry{
			ObjectPath:   norm,
			Size:         info.Size(),
			LastModified: &mod,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return entries, nil
}

func (s *Service) ListObjects(ctx context.Context) ([]ObjectEntry, error) {
	if s == nil {
		return []ObjectEntry{}, nil
	}
	byPath := make(map[string]ObjectEntry)
	addAll := func(list []ObjectEntry) {
		for _, e := range list {
			byPath[e.ObjectPath] = e
		}
	}

	if s.Cfg.StorageDriver == "s3" {
		primary, err := s.listS3Bucket(ctx, "s3")
		if err != nil {
			return nil, err
		}
		addAll(primary)
		if s.HasArchiveS3() {
			if arch, err := s.listS3Bucket(ctx, "archive-s3"); err == nil {
				addAll(arch)
			}
		}
		if local, err := s.listLocalObjects(); err == nil {
			for _, e := range local {
				if IsBotWorkspaceObjectPath(e.ObjectPath) {
					byPath[e.ObjectPath] = e
				}
			}
		}
	} else {
		local, err := s.listLocalObjects()
		if err != nil {
			return nil, err
		}
		addAll(local)
		if s.HasArchiveS3() {
			if arch, err := s.listS3Bucket(ctx, "archive-s3"); err == nil {
				addAll(arch)
			}
		}
	}

	out := make([]ObjectEntry, 0, len(byPath))
	for _, e := range byPath {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ObjectPath < out[j].ObjectPath
	})
	return out, nil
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
