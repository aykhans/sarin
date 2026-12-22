package script

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"go.aykhans.me/sarin/internal/types"
)

// RequestData represents the request data passed to scripts for transformation.
// Scripts can modify any field and the changes will be applied to the actual request.
// Headers, Params, and Cookies use []string values to support multiple values per key.
type RequestData struct {
	Method  string              `json:"method"`
	Path    string              `json:"path"`
	Headers map[string][]string `json:"headers"`
	Params  map[string][]string `json:"params"`
	Cookies map[string][]string `json:"cookies"`
	Body    string              `json:"body"`
}

// Engine defines the interface for script engines (Lua, JavaScript).
// Each engine must be able to transform request data using a user-provided script.
type Engine interface {
	// Transform executes the script's transform function with the given request data.
	// The script should modify the RequestData and return it.
	Transform(req *RequestData) error

	// SetHTTPDoer sets the doer that the script's http.* calls are sent through.
	SetHTTPDoer(doer HTTPDoer)

	// Close releases any resources held by the engine.
	Close()
}

// EngineType represents the type of script engine.
type EngineType string

const (
	EngineTypeLua        EngineType = "lua"
	EngineTypeJavaScript EngineType = "js"
)

// Source represents a loaded script source.
type Source struct {
	Content    string
	EngineType EngineType
}

// LoadSource loads a script from the given source string.
// The source can be:
//   - Inline script: any string not starting with "@"
//   - Escaped "@": strings starting with "@@" (literal "@" at start, returns string without first @)
//   - File reference: "@/path/to/file" or "@./relative/path"
//   - URL reference: "@http://..." or "@https://..."
//
// A read error names the file or URL itself, as os and net/http errors do.
// It can return the following errors:
//   - types.ErrScriptEmpty
//   - *fs.PathError
//   - types.HTTPFetchError
//   - types.HTTPStatusError
func LoadSource(ctx context.Context, source string, engineType EngineType) (*Source, error) {
	if source == "" {
		return nil, types.ErrScriptEmpty
	}

	var content string
	var err error

	switch {
	case strings.HasPrefix(source, "@@"):
		// Escaped @: an inline script starting with a literal @
		content = source[1:] // Remove first @, keep the rest
	case strings.HasPrefix(source, "@"):
		// File or URL reference
		ref := source[1:]
		if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
			content, err = fetchURL(ctx, ref)
		} else {
			content, err = readFile(ref)
		}
		if err != nil {
			return nil, err
		}
	default:
		// Inline script
		content = source
	}

	return &Source{
		Content:    content,
		EngineType: engineType,
	}, nil
}

// LoadSources loads multiple script sources.
// An error is prefixed with the script it came from, such as "lua[1]: ".
// It can return the errors of LoadSource, wrapped.
func LoadSources(ctx context.Context, sources []string, engineType EngineType) ([]*Source, error) {
	loaded := make([]*Source, 0, len(sources))
	for i, src := range sources {
		source, err := LoadSource(ctx, src, engineType)
		if err != nil {
			return nil, fmt.Errorf("%s[%d]: %w", engineType, i, err)
		}
		loaded = append(loaded, source)
	}
	return loaded, nil
}

// ValidateScript validates a script source by loading it and checking syntax.
// It loads the script (from file/URL/inline), parses it, and verifies
// that a 'transform' function is defined.
// It can return the following errors:
//   - types.ErrScriptEmpty
//   - types.ErrScriptTransformMissing
//   - the errors of LoadSource
//   - types.ScriptExecutionError
//   - types.ScriptUnknownEngineError
func ValidateScript(ctx context.Context, source string, engineType EngineType) error {
	// Load the script source
	src, err := LoadSource(ctx, source, engineType)
	if err != nil {
		return err
	}

	// Creating an engine validates the syntax and the transform function
	var engine Engine
	switch engineType {
	case EngineTypeLua:
		engine, err = NewLuaEngine(src.Content)
	case EngineTypeJavaScript:
		engine, err = NewJsEngine(src.Content)
	default:
		return types.NewScriptUnknownEngineError(string(engineType))
	}

	if err != nil {
		return err
	}

	// The engine was only needed for validation
	engine.Close()
	return nil
}

// fetchURL downloads content from an HTTP/HTTPS URL.
// It can return the following errors:
//   - types.HTTPFetchError
//   - types.HTTPStatusError
func fetchURL(ctx context.Context, url string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", types.NewHTTPFetchError(url, err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", types.NewHTTPFetchError(url, err)
	}
	defer resp.Body.Close() //nolint:errcheck

	if resp.StatusCode != http.StatusOK {
		return "", types.NewHTTPStatusError(url, resp.StatusCode, resp.Status)
	}

	// A declared size above the limit is refused before anything is read.
	if resp.ContentLength > types.RemoteFetchLimit {
		return "", types.NewHTTPFetchError(url, types.ErrRemoteFileTooLarge)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, types.RemoteFetchLimit+1))
	if err != nil {
		return "", types.NewHTTPFetchError(url, err)
	}
	if len(data) > types.RemoteFetchLimit {
		return "", types.NewHTTPFetchError(url, types.ErrRemoteFileTooLarge)
	}

	return string(data), nil
}

// readFile reads content from a local file, relative paths from the working directory.
// The error keeps the path as the user wrote it.
// It can return the following errors:
//   - *fs.PathError
func readFile(path string) (string, error) {
	data, err := os.ReadFile(path) //nolint:gosec
	return string(data), err
}
