package sarin

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.aykhans.me/sarin/internal/helpers"
)

// CachedFile holds the cached content and metadata of a file.
type CachedFile struct {
	Content  []byte
	Filename string
}

type FileCache struct {
	ctx            context.Context //nolint:containedctx
	cache          sync.Map        // map[string]*CachedFile
	requestTimeout time.Duration
}

// NewFileCache makes a cache whose downloads stop when ctx ends, as on Ctrl+C.
func NewFileCache(ctx context.Context, requestTimeout time.Duration) *FileCache {
	return &FileCache{
		ctx:            ctx,
		requestTimeout: requestTimeout,
	}
}

// GetOrLoad retrieves a file from cache or loads it using the provided source.
// The source can be a local file path or an HTTP/HTTPS URL.
// It can return the following errors:
//   - *fs.PathError
//   - *url.Error
func (fc *FileCache) GetOrLoad(source string) (*CachedFile, error) {
	if val, ok := fc.cache.Load(source); ok {
		return val.(*CachedFile), nil
	}

	var (
		content  []byte
		filename string
		err      error
	)
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		content, filename, err = fc.fetchURL(source)
	} else {
		content, filename, err = fc.readLocalFile(source)
	}

	if err != nil {
		return nil, err
	}

	file := &CachedFile{Content: content, Filename: filename}

	// If another goroutine cached it first, LoadOrStore returns theirs
	actual, _ := fc.cache.LoadOrStore(source, file)
	return actual.(*CachedFile), nil
}

// readLocalFile reads a file from the local filesystem and returns its content and filename.
// It can return the following errors:
//   - *fs.PathError
func (fc *FileCache) readLocalFile(filePath string) ([]byte, string, error) {
	content, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return nil, "", err
	}
	return content, filepath.Base(filePath), nil
}

// fetchURL downloads file contents from an HTTP/HTTPS URL.
// It can return the following errors:
//   - *url.Error
func (fc *FileCache) fetchURL(rawURL string) ([]byte, string, error) {
	ctx, cancel := context.WithTimeout(fc.ctx, fc.requestTimeout)
	defer cancel()

	content, err := helpers.FetchURL(ctx, rawURL)
	if err != nil {
		return nil, "", err
	}

	// Extract filename from URL path
	filename := path.Base(rawURL)
	if filename == "" || filename == "/" || filename == "." {
		filename = "downloaded_file"
	}

	// Remove query string from filename if present
	if idx := strings.Index(filename, "?"); idx != -1 {
		filename = filename[:idx]
	}

	return content, filename, nil
}
