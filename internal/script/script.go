package script

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"go.aykhans.me/sarin/internal/helpers"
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
//   - ErrEmpty
//   - *fs.PathError
//   - *url.Error
func LoadSource(ctx context.Context, source string, engineType EngineType) (*Source, error) {
	if source == "" {
		return nil, ErrEmpty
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

// Validate checks the script's syntax and its transform function by compiling it once.
// It can return the following errors:
//   - errTransformMissing
//   - errTransformAsync
func (s *Source) Validate() error {
	var (
		engine Engine
		err    error
	)
	switch s.EngineType {
	case EngineTypeLua:
		engine, err = NewLuaEngine(s.Content)
	case EngineTypeJavaScript:
		engine, err = NewJsEngine(s.Content)
	default:
		return fmt.Errorf("unknown engine type: %s", string(s.EngineType))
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
//   - *url.Error
func fetchURL(ctx context.Context, rawURL string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	data, err := helpers.FetchURL(ctx, rawURL)
	return string(data), err
}

// readFile reads content from a local file, relative paths from the working directory.
// The error keeps the path as the user wrote it.
// It can return the following errors:
//   - *fs.PathError
func readFile(path string) (string, error) {
	data, err := os.ReadFile(path) //nolint:gosec
	return string(data), err
}
