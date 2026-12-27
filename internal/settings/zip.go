package settings

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"path"
	"strings"
)

type ZipEntry struct {
	Name    string
	Content []byte
}

type ReadZipOptions struct {
	MaxEntries                int
	MaxTotalUncompressedBytes int64
	MaxEntryUncompressedBytes int64
}

func NormalizeZipEntryName(name string) (string, error) {
	n := strings.ReplaceAll(name, "\\", "/")
	if n == "" || len(n) > 1024 || strings.HasPrefix(n, "/") {
		return "", fmt.Errorf("invalid ZIP entry path")
	}
	if len(n) >= 2 && n[1] == ':' && ((n[0] >= 'a' && n[0] <= 'z') || (n[0] >= 'A' && n[0] <= 'Z')) {
		return "", fmt.Errorf("invalid ZIP entry path")
	}
	for _, r := range n {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("invalid ZIP entry name")
		}
	}
	trimmed := strings.TrimSuffix(n, "/")
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("invalid ZIP entry path")
		}
	}
	return path.Clean(n), nil
}

func WriteZip(entries []ZipEntry) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	seen := map[string]bool{}
	for _, e := range entries {
		name, err := NormalizeZipEntryName(e.Name)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if seen[name] {
			_ = zw.Close()
			return nil, fmt.Errorf("duplicate ZIP entry: %s", name)
		}
		seen[name] = true
		fw, err := zw.Create(name)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := fw.Write(e.Content); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func ReadZip(archive []byte, opts ReadZipOptions) ([]ZipEntry, error) {
	if opts.MaxEntries <= 0 {
		opts.MaxEntries = 10000
	}
	if opts.MaxTotalUncompressedBytes <= 0 {
		opts.MaxTotalUncompressedBytes = 512 * 1024 * 1024
	}
	if opts.MaxEntryUncompressedBytes <= 0 {
		opts.MaxEntryUncompressedBytes = 256 * 1024 * 1024
	}
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, err
	}
	out := make([]ZipEntry, 0, len(zr.File))
	seen := map[string]bool{}
	var total int64
	for _, f := range zr.File {
		if strings.HasSuffix(strings.ReplaceAll(f.Name, "\\", "/"), "/") {
			continue
		}
		name, err := NormalizeZipEntryName(f.Name)
		if err != nil {
			return nil, err
		}
		if seen[name] {
			return nil, fmt.Errorf("duplicate ZIP entry: %s", name)
		}
		if len(out) >= opts.MaxEntries {
			return nil, fmt.Errorf("ZIP archive contains too many entries")
		}
		if int64(f.UncompressedSize64) > opts.MaxEntryUncompressedBytes {
			return nil, fmt.Errorf("ZIP entry exceeds size limit: %s", name)
		}
		total += int64(f.UncompressedSize64)
		if total > opts.MaxTotalUncompressedBytes {
			return nil, fmt.Errorf("ZIP archive exceeds total uncompressed limit")
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(rc, opts.MaxEntryUncompressedBytes+1))
		_ = rc.Close()
		if err != nil {
			return nil, err
		}
		if int64(len(data)) > opts.MaxEntryUncompressedBytes {
			return nil, fmt.Errorf("ZIP entry exceeds size limit: %s", name)
		}
		seen[name] = true
		out = append(out, ZipEntry{Name: name, Content: data})
	}
	return out, nil
}
