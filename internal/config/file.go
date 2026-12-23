package config

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.aykhans.me/sarin/internal/helpers"
	"go.aykhans.me/sarin/internal/types"
	"go.yaml.in/yaml/v4"
)

var _ IParser = ConfigFileParser{}

type ConfigFileParser struct {
	configFile types.ConfigFile
}

func NewConfigFileParser(configFile types.ConfigFile) *ConfigFileParser {
	return &ConfigFileParser{configFile}
}

// Parse parses config file arguments into a Config object.
// A read error names the file itself, as os and net/http errors do.
// It can return the following errors:
// - *fs.PathError
// - *url.Error
// - types.FileError values joined with errors.Join, for problems in the content
func (parser ConfigFileParser) Parse() (*Config, error) {
	return parser.ParseContext(context.Background())
}

// ParseContext is Parse with a parent context for remote fetches.
// It can return the following errors:
//   - the errors of Parse
func (parser ConfigFileParser) ParseContext(parent context.Context) (*Config, error) {
	ctx, cancel := context.WithTimeout(parent, time.Second*30)
	defer cancel()

	configFileData, err := fetchFile(ctx, parser.configFile.Path())
	if err != nil {
		return nil, err
	}

	switch parser.configFile.Type() {
	case types.ConfigFileTypeYAML, types.ConfigFileTypeUnknown:
		return parser.ParseYAML(configFileData)
	default:
		panic("unhandled config file type")
	}
}

// fetchFile retrieves file contents from a local path or HTTP/HTTPS URL.
// It can return the following errors:
//   - *fs.PathError
//   - *url.Error
func fetchFile(ctx context.Context, src string) ([]byte, error) {
	if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
		return helpers.FetchURL(ctx, src)
	}
	return fetchLocal(src)
}

// fetchLocal reads file contents from the local filesystem, relative paths from the working directory.
// The error keeps the path as the user wrote it.
// It can return the following errors:
//   - *fs.PathError
func fetchLocal(src string) ([]byte, error) {
	return os.ReadFile(src) //nolint:gosec
}

// urlField parses while decoding, so a bad URL is reported at its line.
type urlField url.URL

func (field *urlField) UnmarshalYAML(node *yaml.Node) error {
	// Decoding into a string first lets the yaml package check the value and its tag, as for any text field.
	var raw string
	if err := node.Decode(&raw); err != nil {
		if loadError, ok := errors.AsType[*yaml.LoadError](err); ok {
			return errors.New(yamlErrorText(loadError))
		}
		return err //nolint:wrapcheck
	}

	parsed, err := types.ParseURL(raw)
	if err != nil {
		return fmt.Errorf("invalid URL %q: %w", raw, err)
	}
	*field = urlField(*parsed)
	return nil
}

// proxiesField keeps each proxy with its line, so ParseYAML can report every bad one where it is.
// It is a slice, so the yaml package rejects a null-tagged mapping here as it does for the other list fields.
type proxiesField []proxyEntry

// proxyEntry is one proxy, or the problem decoding it when err is set.
type proxyEntry struct {
	value string
	line  int
	err   error
}

// UnmarshalYAML accepts the same shapes as stringOrSliceField and skips null entries, as a []string decode does.
func (field *proxiesField) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		*field = proxiesField{{value: node.Value, line: node.Line}}
		return nil
	case yaml.SequenceNode:
		for _, item := range node.Content {
			var value *string
			if err := item.Decode(&value); err != nil {
				for _, problem := range nodeProblems(item, err) {
					*field = append(*field, proxyEntry{line: problem.line, err: problem.err})
				}
				continue
			}
			if value != nil {
				*field = append(*field, proxyEntry{value: *value, line: item.Line})
			}
		}
		return nil
	default:
		return fmt.Errorf("expected a string or a sequence of strings, but got %s", yamlNodeName(node))
	}
}

type stringOrSliceField []string

func (ss *stringOrSliceField) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		// Handle single string value
		*ss = []string{node.Value}
		return nil
	case yaml.SequenceNode:
		// Handle array of strings
		var slice []string
		if err := node.Decode(&slice); err != nil {
			return err //nolint:wrapcheck
		}
		*ss = slice
		return nil
	default:
		return fmt.Errorf("expected a string or a sequence of strings, but got %s", yamlNodeName(node))
	}
}

// keyValuesField handles flexible YAML formats for key-value pairs.
// Supported formats:
//   - Sequence of maps: [{key1: value1}, {key2: [value2, value3]}]
//   - Single map: {key1: value1, key2: [value2, value3]}
//
// Values can be either a single string or an array of strings.
// A bad entry is kept with its own line, so ParseYAML can report every one.
// It is a slice, so the yaml package rejects a null-tagged mapping here as it does for the other list fields.
type keyValuesField []keyValueEntry

// keyValueEntry is one key with its values, or the problem decoding it when err is set.
type keyValueEntry struct {
	item types.KeyValue[string, []string]
	line int
	err  error
}

// lineError is a problem found while decoding, at the line of the node that caused it.
type lineError struct {
	line int
	err  error
}

// nodeProblems turns an error from decoding node into one lineError per yaml problem, at its own line when known.
func nodeProblems(node *yaml.Node, err error) []lineError {
	var loadErrors []*yaml.LoadError
	if collected, ok := errors.AsType[*yaml.LoadErrors](err); ok {
		loadErrors = collected.Errors
	} else if loadError, ok := errors.AsType[*yaml.LoadError](err); ok {
		loadErrors = []*yaml.LoadError{loadError}
	}
	if len(loadErrors) == 0 {
		return []lineError{{node.Line, err}}
	}

	problems := make([]lineError, len(loadErrors))
	for i, loadError := range loadErrors {
		line := loadError.Mark.Line
		// An alias's error points into its anchor, but the alias line is where the bad value is used.
		if line == 0 || node.Kind == yaml.AliasNode {
			line = node.Line
		}
		problems[i] = lineError{line, errors.New(yamlErrorText(loadError))}
	}
	return problems
}

func (kv *keyValuesField) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.MappingNode:
		// Handle single map: {key1: value1, key2: [value2]}
		kv.unmarshalMapping(node)
	case yaml.SequenceNode:
		// Handle sequence of maps: [{key1: value1}, {key2: value2}]
		for _, item := range node.Content {
			if item.Kind != yaml.MappingNode {
				kv.addProblem(item, fmt.Errorf("expected a mapping in sequence, but got %s", yamlNodeName(item)))
				continue
			}
			kv.unmarshalMapping(item)
		}
	default:
		return fmt.Errorf("expected a mapping or sequence of mappings, but got %s", yamlNodeName(node))
	}
	return nil
}

func (kv *keyValuesField) addProblem(node *yaml.Node, err error) {
	*kv = append(*kv, keyValueEntry{line: node.Line, err: err})
}

func (kv *keyValuesField) unmarshalMapping(node *yaml.Node) {
	// MappingNode content is [key1, value1, key2, value2, ...]
	for i := 0; i < len(node.Content); i += 2 {
		keyNode := node.Content[i]
		valueNode := node.Content[i+1]

		if keyNode.Kind != yaml.ScalarNode {
			kv.addProblem(keyNode, fmt.Errorf("expected a string key, but got %s", yamlNodeName(keyNode)))
			continue
		}

		key := keyNode.Value
		var values []string

		switch valueNode.Kind {
		case yaml.ScalarNode:
			values = []string{valueNode.Value}
		case yaml.SequenceNode:
			// An empty list leaves the key no value to send, which the request generator cannot handle.
			if len(valueNode.Content) == 0 {
				kv.addProblem(valueNode, fmt.Errorf("expected at least one value for key %q, but got an empty list", key))
				continue
			}
			for _, v := range valueNode.Content {
				if v.Kind != yaml.ScalarNode {
					kv.addProblem(v, fmt.Errorf("expected string values in array for key %q, but got %s", key, yamlNodeName(v)))
					continue
				}
				values = append(values, v.Value)
			}
		default:
			kv.addProblem(valueNode, fmt.Errorf("expected a string or array of strings for key %q, but got %s", key, yamlNodeName(valueNode)))
			continue
		}

		*kv = append(*kv, keyValueEntry{item: types.KeyValue[string, []string]{Key: key, Value: values}})
	}
}

type configYAML struct {
	ShowConfig      *bool              `yaml:"showConfig"`
	ConfigFiles     stringOrSliceField `yaml:"configFile"`
	Concurrency     *uint              `yaml:"concurrency"`
	RequestCount    *uint64            `yaml:"requests"`
	Duration        *time.Duration     `yaml:"duration"`
	LogLevel        *string            `yaml:"logLevel"`
	LogFile         *string            `yaml:"logFile"`
	Progress        *string            `yaml:"progress"`
	Output          *string            `yaml:"output"`
	DryRun          *bool              `yaml:"dryRun"`
	URL             *urlField          `yaml:"url"`
	Method          stringOrSliceField `yaml:"method"`
	Bodies          stringOrSliceField `yaml:"body"`
	Params          keyValuesField     `yaml:"params"`
	Headers         keyValuesField     `yaml:"headers"`
	Cookies         keyValuesField     `yaml:"cookies"`
	Proxies         proxiesField       `yaml:"proxy"`
	Values          stringOrSliceField `yaml:"values"`
	Timeout         *time.Duration     `yaml:"timeout"`
	MaxResponseBody *byteSize          `yaml:"maxResponseBody"`
	Insecure        *bool              `yaml:"insecure"`
	Lua             stringOrSliceField `yaml:"lua"`
	Js              stringOrSliceField `yaml:"js"`
}

// ParseYAML parses YAML config file arguments into a Config object.
// It can return the following errors:
//   - types.FileError values naming the file and line, joined with errors.Join
func (parser ConfigFileParser) ParseYAML(data []byte) (*Config, error) {
	var (
		config     = &Config{}
		parsedData = &configYAML{}
		path       = parser.configFile.Path()
	)

	// A file that is not valid YAML or holds a second document is reported as only that, nothing in it is decoded.
	if err := checkSingleDocument(path, data); err != nil {
		return nil, err
	}

	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	var fileErrors []types.FileError
	// The decoder returns a bare io.EOF for an empty file, errors.Is would also match a wrapped one.
	if err := decoder.Decode(parsedData); err != nil && err != io.EOF { //nolint:errorlint
		// Type errors leave the rest of the file decoded, so the proxy checks below still run.
		if _, ok := errors.AsType[*yaml.LoadErrors](err); !ok {
			return nil, joinFileErrors(yamlFileErrors(path, err))
		}
		fileErrors = yamlFileErrors(path, err)
	}

	config.ShowConfig = parsedData.ShowConfig

	if len(parsedData.ConfigFiles) > 0 {
		for _, configFile := range parsedData.ConfigFiles {
			config.Files = append(config.Files, *types.ParseConfigFile(configFile))
		}
	}

	config.Concurrency = parsedData.Concurrency
	config.Requests = parsedData.RequestCount
	config.Duration = parsedData.Duration
	config.LogLevel = parsedData.LogLevel
	config.LogFile = parsedData.LogFile

	if parsedData.Progress != nil {
		config.Progress = new(ConfigProgressType(*parsedData.Progress))
	}

	if parsedData.Output != nil {
		config.Output = new(ConfigOutputType(*parsedData.Output))
	}

	config.DryRun = parsedData.DryRun
	config.URL = (*url.URL)(parsedData.URL)

	config.Methods = append(config.Methods, parsedData.Method...)
	config.Bodies = append(config.Bodies, parsedData.Bodies...)
	for _, kv := range keyValueItems(path, parsedData.Params, &fileErrors) {
		config.Params = append(config.Params, types.Param(kv))
	}
	for _, kv := range keyValueItems(path, parsedData.Headers, &fileErrors) {
		config.Headers = append(config.Headers, types.Header(kv))
	}
	for _, kv := range keyValueItems(path, parsedData.Cookies, &fileErrors) {
		config.Cookies = append(config.Cookies, types.Cookie(kv))
	}
	for _, proxy := range parsedData.Proxies {
		if proxy.err != nil {
			fileErrors = append(fileErrors, types.NewFileError(path, proxy.line, proxy.err))
			continue
		}
		if err := config.Proxies.Parse(proxy.value); err != nil {
			fileErrors = append(fileErrors, types.NewFileError(path, proxy.line, fmt.Errorf("invalid proxy %q: %w", proxy.value, err)))
		}
	}
	if len(fileErrors) > 0 {
		return nil, joinFileErrors(fileErrors)
	}

	config.Values = append(config.Values, parsedData.Values...)
	config.Timeout = parsedData.Timeout
	if parsedData.MaxResponseBody != nil {
		config.MaxResponseBody = new(uint64(*parsedData.MaxResponseBody))
	}
	config.Insecure = parsedData.Insecure
	config.Lua = append(config.Lua, parsedData.Lua...)
	config.Js = append(config.Js, parsedData.Js...)

	return config, nil
}

// keyValueItems returns the decoded items of field and adds a FileError for each bad entry to fileErrors.
func keyValueItems(path string, field keyValuesField, fileErrors *[]types.FileError) []types.KeyValue[string, []string] {
	items := make([]types.KeyValue[string, []string], 0, len(field))
	for _, entry := range field {
		if entry.err != nil {
			*fileErrors = append(*fileErrors, types.NewFileError(path, entry.line, entry.err))
			continue
		}
		items = append(items, entry.item)
	}
	return items
}

// configYAMLTypeName is the Go type name the yaml package puts in its messages.
var configYAMLTypeName = reflect.TypeFor[configYAML]().String()

// checkSingleDocument fails when the file is not valid YAML or holds more than one document, a trailing empty one aside.
// Decode reads only the first document, so anything after a "---" would be dropped silently.
// It can return the following errors:
//   - types.FileError, with errYAMLMultipleDocuments at the line the second document starts
//   - types.FileError values for a syntax error, joined with errors.Join
func checkSingleDocument(path string, data []byte) error {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	for index := 0; ; index++ {
		var document yaml.Node
		err := decoder.Decode(&document)
		if err == io.EOF { //nolint:errorlint
			return nil
		}
		if err != nil {
			return joinFileErrors(yamlFileErrors(path, err))
		}
		if index > 0 && !isEmptyDocument(&document) {
			return types.NewFileError(path, document.Line, errYAMLMultipleDocuments)
		}
	}
}

// isEmptyDocument reports whether a document holds nothing, which a trailing "---" produces.
// A null tag alone is not enough, since a user can hang it on a mapping that does hold content.
func isEmptyDocument(node *yaml.Node) bool {
	if len(node.Content) == 0 {
		return true
	}
	root := node.Content[0]
	return root.Kind == yaml.ScalarNode && root.Tag == "!!null"
}

// yamlFileErrors turns yaml decode errors into one types.FileError per problem.
// Errors from building the config arrive collected, everything earlier arrives on its own.
func yamlFileErrors(path string, err error) []types.FileError {
	if loadErrors, ok := errors.AsType[*yaml.LoadErrors](err); ok && len(loadErrors.Errors) > 0 {
		fileErrors := make([]types.FileError, len(loadErrors.Errors))
		for i, loadError := range loadErrors.Errors {
			fileErrors[i] = yamlFileError(path, loadError)
		}
		return fileErrors
	}

	if loadError, ok := errors.AsType[*yaml.LoadError](err); ok {
		return []types.FileError{yamlFileError(path, loadError)}
	}

	return []types.FileError{types.NewFileError(path, 0, err)}
}

// joinFileErrors joins the errors in line order, so they read top to bottom like the file.
func joinFileErrors(fileErrors []types.FileError) error {
	slices.SortStableFunc(fileErrors, func(a, b types.FileError) int { return cmp.Compare(a.Line, b.Line) })

	errs := make([]error, len(fileErrors))
	for i, fileError := range fileErrors {
		errs[i] = fileError
	}
	return errors.Join(errs...)
}

// yamlFileError places one error at the line where reading gave up.
func yamlFileError(path string, loadError *yaml.LoadError) types.FileError {
	return types.NewFileError(path, loadError.Mark.Line, errors.New(yamlErrorText(loadError)))
}

// yamlErrorText renders one error as "while scanning a plain scalar: found a tab character".
// The mark is where reading gave up and the context mark starts the construct that broke.
func yamlErrorText(loadError *yaml.LoadError) string {
	var builder strings.Builder
	if loadError.ContextMsg != "" {
		builder.WriteString(loadError.ContextMsg)
		builder.WriteString(": ")
	}
	builder.WriteString(yamlErrorMessage(loadError.Message))

	start := loadError.ContextMark
	if loadError.ContextMsg != "" && start.Line > 0 && start.Line != loadError.Mark.Line {
		fmt.Fprintf(&builder, " (started at line %d)", start.Line)
	}

	return builder.String()
}

// yamlTypeNames maps the Go types and YAML tags the yaml package prints to words a user knows.
var yamlTypeNames = map[string]string{
	"!!str":                     "text",
	"!!int":                     "a number",
	"!!float":                   "a number",
	"!!bool":                    "true or false",
	"!!seq":                     "a list",
	"!!map":                     "a mapping",
	"!!null":                    "an empty value",
	"!!timestamp":               "a date",
	"!!binary":                  "binary data",
	"string":                    "text",
	"bool":                      "true or false",
	"uint":                      "a whole number of 0 or more",
	"uint64":                    "a whole number of 0 or more",
	"time.Duration":             "a duration such as 10s",
	"config.stringOrSliceField": "a string or a list of strings",
	"config.proxiesField":       "a string or a list of strings",
	"config.keyValuesField":     "a mapping or a list of mappings",
	"config.keyValueEntry":      "a mapping",
	"config.proxyEntry":         "text",
	configYAMLTypeName:          "a mapping of config keys",
}

// yamlNodeName names what a node holds, so an error can say "a list" instead of a kind number.
// A tag that contradicts the shape is kept, since the shape alone would read as a contradiction.
func yamlNodeName(node *yaml.Node) string {
	if name, ok := yamlTypeNames[node.Tag]; ok && yamlTagKind(node.Tag) == node.Kind {
		return name
	}
	if node.Tag == "" {
		return yamlKindName(node.Kind)
	}
	return yamlKindName(node.Kind) + " tagged " + node.Tag
}

// yamlTagKind returns the node shape a tag belongs on, so a mismatch can be spotted.
func yamlTagKind(tag string) yaml.Kind {
	switch tag {
	case "!!seq":
		return yaml.SequenceNode
	case "!!map":
		return yaml.MappingNode
	default:
		return yaml.ScalarNode
	}
}

// yamlKindName names a node by its shape, for when its tag says nothing a user would know.
func yamlKindName(kind yaml.Kind) string {
	switch kind {
	case yaml.SequenceNode:
		return "a list"
	case yaml.MappingNode:
		return "a mapping"
	case yaml.AliasNode:
		return "an alias"
	default:
		return "a value"
	}
}

// yamlErrorMessage turns "field x not found in type config.configYAML" into "unknown key "x"".
func yamlErrorMessage(message string) string {
	if field, ok := strings.CutSuffix(message, " not found in type "+configYAMLTypeName); ok {
		if name, ok := strings.CutPrefix(field, "field "); ok {
			return fmt.Sprintf("unknown key %q", name)
		}
	}

	// The user controls the value, so the rightmost separator is the only one that is ours.
	// After "as a" comes the tag the user wrote, after "into" comes the type the key accepts.
	if names, ok := strings.CutPrefix(message, "cannot construct "); ok {
		at, width, tagged := -1, 0, false
		for index, separator := range []string{" into ", " as a "} {
			if found := strings.LastIndex(names, separator); found > at {
				at, width, tagged = found, len(separator), index == 1
			}
		}
		if at >= 0 {
			got, want := yamlGotName(names[:at]), yamlWantedName(names[at+width:])
			if tagged {
				return fmt.Sprintf("%s is not %s", got, want)
			}
			return fmt.Sprintf("expected %s, but got %s", want, got)
		}
	}

	return strings.ReplaceAll(message, configYAMLTypeName, "the config file")
}

// yamlWantedName names what a key accepts, which the yaml package prints as a Go type.
func yamlWantedName(text string) string {
	if name, ok := yamlTypeNames[text]; ok {
		return name
	}
	return text
}

// yamlGotName names what the file held, which the yaml package prints as a tag and sometimes a value.
// A tag the user would not know stays in the text, since without it the message reads as nonsense.
func yamlGotName(text string) string {
	// A collection tag carries no backticks, so a scalar wearing one arrives glued to it.
	for _, tag := range []string{"!!seq", "!!map"} {
		if value, ok := strings.CutPrefix(text, tag); ok && value != "" {
			return yamlValueText(value) + " tagged " + tag
		}
	}

	tag, value, _ := strings.Cut(text, " ")
	value = strings.TrimSuffix(strings.TrimPrefix(value, "`"), "`")

	name, known := yamlTypeNames[tag]
	switch {
	case known && value != "":
		return yamlValueText(value)
	case known:
		return name
	case value != "":
		return yamlValueText(value) + " tagged " + tag
	default:
		return "a value tagged " + tag
	}
}

// yamlValueText quotes a value, saying so when the yaml package shortened it to seven characters.
func yamlValueText(value string) string {
	if start, ok := strings.CutSuffix(value, "..."); ok && len(start) == 7 {
		return "a value starting with " + strconv.Quote(start)
	}
	return strconv.Quote(value)
}
