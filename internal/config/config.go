package config

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.aykhans.me/sarin/internal/sarin"
	"go.aykhans.me/sarin/internal/script"
	"go.aykhans.me/sarin/internal/types"
	"go.aykhans.me/sarin/internal/version"
	"go.yaml.in/yaml/v4"
)

var Defaults = struct {
	UserAgent       string
	Method          string
	RequestTimeout  time.Duration
	MaxResponseBody uint64
	Concurrency     uint
	ShowConfig      bool
	Progress        ConfigProgressType
	Insecure        bool
	Output          ConfigOutputType
	DryRun          bool
	LogLevel        string
}{
	UserAgent:       "Sarin/" + version.Version,
	Method:          "GET",
	RequestTimeout:  time.Second * 10,
	MaxResponseBody: 10 << 20, // 10 MiB
	Concurrency:     1,
	ShowConfig:      false,
	Progress:        ConfigProgressTypeBar,
	Insecure:        false,
	Output:          ConfigOutputTypeTable,
	DryRun:          false,
	LogLevel:        "error",
}

var (
	ValidProxySchemes      = []string{"http", "https", "socks5", "socks5h"}
	ValidRequestURLSchemes = []string{"http", "https"}
	ValidLogLevels         = []string{"info", "error"}
)

type IParser interface {
	Parse() (*Config, error)
}

type ConfigOutputType string

var (
	ConfigOutputTypeTable ConfigOutputType = "table"
	ConfigOutputTypeJSON  ConfigOutputType = "json"
	ConfigOutputTypeYAML  ConfigOutputType = "yaml"
	ConfigOutputTypeNone  ConfigOutputType = "none"
)

type ConfigProgressType string

var (
	ConfigProgressTypeBar  ConfigProgressType = "bar"
	ConfigProgressTypeNone ConfigProgressType = "none"
)

type Config struct {
	ShowConfig      *bool               `yaml:"showConfig,omitempty"`
	Files           []types.ConfigFile  `yaml:"files,omitempty"`
	Methods         []string            `yaml:"methods,omitempty"`
	URL             *url.URL            `yaml:"url,omitempty"`
	Timeout         *time.Duration      `yaml:"timeout,omitempty"`
	MaxResponseBody *uint64             `yaml:"maxResponseBody,omitempty"`
	Concurrency     *uint               `yaml:"concurrency,omitempty"`
	Requests        *uint64             `yaml:"requests,omitempty"`
	Duration        *time.Duration      `yaml:"duration,omitempty"`
	Progress        *ConfigProgressType `yaml:"progress,omitempty"`
	Output          *ConfigOutputType   `yaml:"output,omitempty"`
	Insecure        *bool               `yaml:"insecure,omitempty"`
	DryRun          *bool               `yaml:"dryRun,omitempty"`
	Params          types.Params        `yaml:"params,omitempty"`
	Headers         types.Headers       `yaml:"headers,omitempty"`
	Cookies         types.Cookies       `yaml:"cookies,omitempty"`
	Bodies          []string            `yaml:"bodies,omitempty"`
	Proxies         types.Proxies       `yaml:"proxies,omitempty"`
	Values          []string            `yaml:"values,omitempty"`
	Lua             []string            `yaml:"lua,omitempty"`
	Js              []string            `yaml:"js,omitempty"`
	LogLevel        *string             `yaml:"logLevel,omitempty"`
	LogFile         *string             `yaml:"logFile,omitempty"`
}

func (config Config) MarshalYAML() (any, error) {
	const randomValueComment = "Cycles through all values, with a new random start each round"

	toNode := func(v any) *yaml.Node {
		node := &yaml.Node{}
		_ = node.Encode(v)
		return node
	}

	addField := func(content *[]*yaml.Node, key string, value *yaml.Node, comment string) {
		if value.Kind == 0 || (value.Kind == yaml.ScalarNode && value.Value == "") ||
			(value.Kind == yaml.SequenceNode && len(value.Content) == 0) {
			return
		}
		keyNode := &yaml.Node{Kind: yaml.ScalarNode, Value: key, LineComment: comment}
		*content = append(*content, keyNode, value)
	}

	addStringSlice := func(content *[]*yaml.Node, key string, items []string, withComment bool) {
		comment := ""
		if withComment && len(items) > 1 {
			comment = randomValueComment
		}
		switch len(items) {
		case 1:
			addField(content, key, toNode(items[0]), "")
		default:
			addField(content, key, toNode(items), comment)
		}
	}

	marshalKeyValues := func(items []types.KeyValue[string, []string]) *yaml.Node {
		seqNode := &yaml.Node{Kind: yaml.SequenceNode}
		for _, item := range items {
			keyNode := &yaml.Node{Kind: yaml.ScalarNode, Value: item.Key}
			var valueNode *yaml.Node

			switch len(item.Value) {
			case 1:
				valueNode = &yaml.Node{Kind: yaml.ScalarNode, Value: item.Value[0]}
			default:
				valueNode = &yaml.Node{Kind: yaml.SequenceNode}
				for _, v := range item.Value {
					valueNode.Content = append(valueNode.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: v})
				}
				if len(item.Value) > 1 {
					keyNode.LineComment = randomValueComment
				}
			}

			mapNode := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{keyNode, valueNode}}
			seqNode.Content = append(seqNode.Content, mapNode)
		}
		return seqNode
	}

	root := &yaml.Node{Kind: yaml.MappingNode}
	content := &root.Content

	// showConfig is left out, so a saved config runs instead of printing itself.
	addStringSlice(content, "method", config.Methods, true)

	if config.URL != nil {
		addField(content, "url", toNode(config.URL.String()), "")
	}
	if config.Timeout != nil {
		addField(content, "timeout", toNode(*config.Timeout), "")
	}
	if config.MaxResponseBody != nil {
		addField(content, "maxResponseBody", toNode(types.FormatByteSize(*config.MaxResponseBody)), "")
	}
	if config.Concurrency != nil {
		addField(content, "concurrency", toNode(*config.Concurrency), "")
	}
	if config.Requests != nil {
		addField(content, "requests", toNode(*config.Requests), "")
	}
	if config.Duration != nil {
		addField(content, "duration", toNode(*config.Duration), "")
	}
	if config.Progress != nil {
		addField(content, "progress", toNode(string(*config.Progress)), "")
	}
	if config.Output != nil {
		addField(content, "output", toNode(string(*config.Output)), "")
	}
	if config.Insecure != nil {
		addField(content, "insecure", toNode(*config.Insecure), "")
	}
	if config.DryRun != nil {
		addField(content, "dryRun", toNode(*config.DryRun), "")
	}

	if len(config.Params) > 0 {
		items := make([]types.KeyValue[string, []string], len(config.Params))
		for i, p := range config.Params {
			items[i] = types.KeyValue[string, []string](p)
		}
		addField(content, "params", marshalKeyValues(items), "")
	}
	if len(config.Headers) > 0 {
		items := make([]types.KeyValue[string, []string], len(config.Headers))
		for i, h := range config.Headers {
			items[i] = types.KeyValue[string, []string](h)
		}
		addField(content, "headers", marshalKeyValues(items), "")
	}
	if len(config.Cookies) > 0 {
		items := make([]types.KeyValue[string, []string], len(config.Cookies))
		for i, c := range config.Cookies {
			items[i] = types.KeyValue[string, []string](c)
		}
		addField(content, "cookies", marshalKeyValues(items), "")
	}

	addStringSlice(content, "body", config.Bodies, true)

	if len(config.Proxies) > 0 {
		proxyStrings := make([]string, len(config.Proxies))
		for i, p := range config.Proxies {
			proxyStrings[i] = p.String()
		}
		addStringSlice(content, "proxy", proxyStrings, true)
	}

	addStringSlice(content, "values", config.Values, false)
	addStringSlice(content, "lua", config.Lua, false)
	addStringSlice(content, "js", config.Js, false)
	if config.LogLevel != nil {
		addField(content, "logLevel", toNode(*config.LogLevel), "")
	}

	if config.LogFile != nil {
		addField(content, "logFile", toNode(*config.LogFile), "")
	}

	return root, nil
}

// Print writes the final config as YAML to stdout.
// It can return the following errors:
//   - *fs.PathError, when writing to stdout fails
func (config Config) Print() error {
	configYAML, err := yaml.Marshal(config)
	if err != nil {
		return err
	}

	// Write the YAML exactly as marshaled, so a saved file loads back unchanged.
	_, err = os.Stdout.Write(configYAML)
	return err
}

func (config *Config) Merge(newConfig *Config) {
	config.Files = append(config.Files, newConfig.Files...)
	if len(newConfig.Methods) > 0 {
		config.Methods = newConfig.Methods
	}
	if newConfig.URL != nil {
		config.URL = newConfig.URL
	}
	if newConfig.Timeout != nil {
		config.Timeout = newConfig.Timeout
	}
	if newConfig.MaxResponseBody != nil {
		config.MaxResponseBody = newConfig.MaxResponseBody
	}
	if newConfig.Concurrency != nil {
		config.Concurrency = newConfig.Concurrency
	}
	if newConfig.Requests != nil {
		config.Requests = newConfig.Requests
	}
	if newConfig.Duration != nil {
		config.Duration = newConfig.Duration
	}
	if newConfig.ShowConfig != nil {
		config.ShowConfig = newConfig.ShowConfig
	}
	if newConfig.Progress != nil {
		config.Progress = newConfig.Progress
	}
	if newConfig.Output != nil {
		config.Output = newConfig.Output
	}
	if newConfig.Insecure != nil {
		config.Insecure = newConfig.Insecure
	}
	if newConfig.DryRun != nil {
		config.DryRun = newConfig.DryRun
	}
	if len(newConfig.Params) != 0 {
		config.Params = append(config.Params, newConfig.Params...)
	}
	if len(newConfig.Headers) != 0 {
		config.Headers = append(config.Headers, newConfig.Headers...)
	}
	if len(newConfig.Cookies) != 0 {
		config.Cookies = append(config.Cookies, newConfig.Cookies...)
	}
	if len(newConfig.Bodies) != 0 {
		config.Bodies = newConfig.Bodies
	}
	if len(newConfig.Proxies) != 0 {
		config.Proxies.Append(newConfig.Proxies...)
	}
	if len(newConfig.Values) != 0 {
		config.Values = append(config.Values, newConfig.Values...)
	}
	if len(newConfig.Lua) != 0 {
		config.Lua = append(config.Lua, newConfig.Lua...)
	}
	if len(newConfig.Js) != 0 {
		config.Js = append(config.Js, newConfig.Js...)
	}
	if newConfig.LogLevel != nil {
		config.LogLevel = newConfig.LogLevel
	}
	if newConfig.LogFile != nil {
		config.LogFile = newConfig.LogFile
	}
}

func (config *Config) SetDefaults() {
	if config.URL != nil && len(config.URL.Query()) > 0 {
		urlParams := types.Params{}
		for key, values := range config.URL.Query() {
			for _, value := range values {
				urlParams = append(urlParams, types.Param{
					Key:   key,
					Value: []string{value},
				})
			}
		}

		config.Params = append(urlParams, config.Params...)
		config.URL.RawQuery = ""
	}

	if len(config.Methods) == 0 {
		config.Methods = []string{Defaults.Method}
	}
	if config.Timeout == nil {
		config.Timeout = &Defaults.RequestTimeout
	}
	if config.MaxResponseBody == nil {
		config.MaxResponseBody = &Defaults.MaxResponseBody
	}
	if config.Concurrency == nil {
		config.Concurrency = new(Defaults.Concurrency)
	}
	if config.ShowConfig == nil {
		config.ShowConfig = new(Defaults.ShowConfig)
	}
	if config.Progress == nil {
		config.Progress = new(Defaults.Progress)
	}
	if config.Insecure == nil {
		config.Insecure = new(Defaults.Insecure)
	}
	if config.DryRun == nil {
		config.DryRun = new(Defaults.DryRun)
	}
	if !config.Headers.Has("User-Agent") {
		config.Headers = append(config.Headers, types.Header{Key: "User-Agent", Value: []string{Defaults.UserAgent}})
	}

	if config.Output == nil {
		config.Output = new(Defaults.Output)
	}

	if config.LogLevel == nil {
		config.LogLevel = new(Defaults.LogLevel)
	}

	if config.LogFile == nil {
		config.LogFile = new("")
	}
}

// fieldError renders `field "value": reason`, or `field: reason` without a value.
func fieldError(field, value string, err error) error {
	if value == "" {
		return fmt.Errorf("%s: %w", field, err)
	}
	return fmt.Errorf("%s %q: %w", field, value, err)
}

// Validate validates the config fields.
// Fields are named by their YAML keys, the names -show-config prints.
// It can return the following errors, one per problem, joined with errors.Join:
//   - errRequired
//   - errNotPositive
//   - text/template parse errors
func (config Config) Validate() error {
	var errs []error
	addFieldError := func(field, value string, err error) {
		errs = append(errs, fieldError(field, value, err))
	}

	if len(config.Methods) == 0 {
		addFieldError("method", "", errRequired)
	}

	switch {
	case config.URL == nil:
		addFieldError("url", "", errRequired)
	case !slices.Contains(ValidRequestURLSchemes, config.URL.Scheme):
		addFieldError("url", config.URL.String(), fmt.Errorf("scheme must be one of %s", strings.Join(ValidRequestURLSchemes, ", ")))
	case config.URL.Host == "":
		addFieldError("url", config.URL.String(), errors.New("host is missing"))
	}

	switch {
	case config.Concurrency == nil:
		addFieldError("concurrency", "", errRequired)
	case *config.Concurrency == 0:
		addFieldError("concurrency", "0", errNotPositive)
	case *config.Concurrency > 100_000_000:
		addFieldError("concurrency", strconv.FormatUint(uint64(*config.Concurrency), 10), errors.New("must not exceed 100,000,000"))
	}

	switch {
	case config.Requests == nil && config.Duration == nil:
		errs = append(errs, errors.New("either requests or duration is required"))
	case config.Duration != nil && *config.Duration <= 0:
		addFieldError("duration", config.Duration.String(), errNotPositive)
	case config.Requests != nil && config.Duration == nil && *config.Requests == 0:
		addFieldError("requests", "0", errNotPositive)
	}

	switch {
	case config.Timeout == nil:
		addFieldError("timeout", "", errRequired)
	case *config.Timeout < 1:
		addFieldError("timeout", config.Timeout.String(), errNotPositive)
	}

	if config.MaxResponseBody != nil && *config.MaxResponseBody > types.ByteSizeLimit {
		addFieldError(
			"maxResponseBody",
			types.FormatByteSize(*config.MaxResponseBody),
			errors.New("must not exceed "+types.FormatByteSize(types.ByteSizeLimit)),
		)
	}

	if config.ShowConfig == nil {
		addFieldError("showConfig", "", errRequired)
	}

	if config.Progress == nil {
		addFieldError("progress", "", errRequired)
	} else {
		switch *config.Progress {
		case ConfigProgressTypeBar, ConfigProgressTypeNone:
		default:
			addFieldError("progress", string(*config.Progress), fmt.Errorf("must be one of %s, %s", ConfigProgressTypeBar, ConfigProgressTypeNone))
		}
	}

	if config.Output == nil {
		addFieldError("output", "", errRequired)
	} else {
		switch *config.Output {
		case ConfigOutputTypeTable, ConfigOutputTypeJSON, ConfigOutputTypeYAML, ConfigOutputTypeNone:
		default:
			validOutputs := []string{string(ConfigOutputTypeTable), string(ConfigOutputTypeJSON), string(ConfigOutputTypeYAML), string(ConfigOutputTypeNone)}
			addFieldError("output", string(*config.Output), fmt.Errorf("must be one of %s", strings.Join(validOutputs, ", ")))
		}
	}

	if config.Insecure == nil {
		addFieldError("insecure", "", errRequired)
	}

	if config.DryRun == nil {
		addFieldError("dryRun", "", errRequired)
	}

	if config.LogLevel != nil {
		for _, level := range sarin.SplitLogLevels(*config.LogLevel) {
			if !slices.Contains(ValidLogLevels, level) {
				addFieldError("logLevel", level, fmt.Errorf("must be one of %s", strings.Join(ValidLogLevels, ", ")))
			}
		}
	}

	if config.LogFile != nil && *config.LogFile != "" {
		dir := filepath.Dir(*config.LogFile)
		if info, err := os.Stat(dir); err != nil {
			addFieldError("logFile", *config.LogFile, err)
		} else if !info.IsDir() {
			addFieldError("logFile", *config.LogFile, fmt.Errorf("%s is not a directory", dir))
		}
	}

	for i, proxy := range config.Proxies {
		if !slices.Contains(ValidProxySchemes, proxy.Scheme) {
			addFieldError(
				fmt.Sprintf("proxy[%d]", i),
				proxy.String(),
				fmt.Errorf("scheme must be one of %s", strings.Join(ValidProxySchemes, ", ")),
			)
		}
	}

	errs = append(errs, ValidateTemplates(&config)...)

	return errors.Join(errs...)
}

// LoadScripts reads every Lua and JavaScript script once and checks that it compiles.
// A @file or @url reference is quoted in errors, an inline script is not, since it can span many lines.
// It can return the following errors, one per bad script, joined with errors.Join:
//   - script.ErrEmpty
//   - errScriptSourceEmpty
//   - errScriptURLNoHost
//   - the errors of script.LoadSource and script.Source.Validate
func (config Config) LoadScripts(ctx context.Context) (lua, js []*script.Source, err error) {
	// Remote scripts get 30 seconds, ending sooner on a stop.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	var errs []error
	load := func(field string, sources []string, engineType script.EngineType) []*script.Source {
		loaded := make([]*script.Source, 0, len(sources))
		for i, scriptSrc := range sources {
			if ctx.Err() != nil {
				break
			}
			name := fmt.Sprintf("%s[%d]", field, i)
			value := ""
			if strings.HasPrefix(scriptSrc, "@") && !strings.HasPrefix(scriptSrc, "@@") {
				value = scriptSrc
			}
			if err := validateScriptSource(scriptSrc); err != nil {
				errs = append(errs, fieldError(name, value, err))
				continue
			}
			// A fetch a stop aborted is no fault of the script, so it is not reported.
			source, err := script.LoadSource(ctx, scriptSrc, engineType)
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					errs = append(errs, fieldError(name, value, err))
				}
				continue
			}
			if err := source.Validate(); err != nil {
				errs = append(errs, fieldError(name, value, err))
				continue
			}
			loaded = append(loaded, source)
		}
		return loaded
	}

	lua = load("lua", config.Lua, script.EngineTypeLua)
	js = load("js", config.Js, script.EngineTypeJavaScript)
	return lua, js, errors.Join(errs...)
}

// ReadAllConfigs reads the CLI, env and config file sources and merges them.
// The command line is read first, so -h and -v work whatever the env holds.
// It prints nothing, the caller reports what it returns.
// It can return the following errors:
// - flag.ErrHelp
// - ErrVersion
// - types.UsageError
// - the errors of ConfigENVParser.Parse and ConfigFileParser.Parse
// - the context error, once ctx is cancelled
func ReadAllConfigs(ctx context.Context) (*Config, error) {
	cliConfig, err := NewConfigCLIParser(os.Args).Parse()
	if err != nil {
		return nil, err
	}

	envConfig, err := NewConfigENVParser("SARIN").Parse()
	if err != nil {
		return nil, err
	}

	for _, configFile := range append(envConfig.Files, cliConfig.Files...) {
		fileConfig, err := parseConfigFile(ctx, configFile, 10)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, err
		}

		envConfig.Merge(fileConfig)
	}

	envConfig.Merge(cliConfig)

	return envConfig, nil
}

// parseConfigFile recursively parses a config file and its nested files up to maxDepth levels.
// Returns the merged configuration or an error if parsing fails.
// Each error names the file it came from, so a nested file fails under its own name.
// It can return the following errors:
//   - the errors of ConfigFileParser.Parse
func parseConfigFile(ctx context.Context, configFile types.ConfigFile, maxDepth int) (*Config, error) {
	configFileParser := NewConfigFileParser(configFile)
	fileConfig, err := configFileParser.ParseContext(ctx)
	if err != nil {
		return nil, err
	}

	if maxDepth <= 0 {
		return fileConfig, nil
	}

	for _, c := range fileConfig.Files {
		innerFileConfig, err := parseConfigFile(ctx, c, maxDepth-1)
		if err != nil {
			return nil, err
		}

		innerFileConfig.Merge(fileConfig)
		fileConfig = innerFileConfig
	}

	return fileConfig, nil
}

// validateScriptSource validates a script source string.
// Scripts can be:
//   - Inline script: any string not starting with "@"
//   - Escaped "@": strings starting with "@@" (literal "@" at start)
//   - File reference: "@/path/to/file" or "@./relative/path"
//   - URL reference: "@http://..." or "@https://..."
//
// It can return the following errors:
//   - script.ErrEmpty
//   - errScriptSourceEmpty
//   - errScriptURLNoHost
//   - the cause from types.ParseURL
func validateScriptSource(scriptSrc string) error {
	// Empty script is invalid
	if scriptSrc == "" {
		return script.ErrEmpty
	}

	// Not a file/URL reference, so it's an inline script
	if !strings.HasPrefix(scriptSrc, "@") {
		return nil
	}

	// Escaped @ - it's an inline script starting with literal @
	if strings.HasPrefix(scriptSrc, "@@") {
		return nil
	}

	// It's a file or URL reference, so validate the source
	source := scriptSrc[1:] // Remove the @ prefix

	if source == "" {
		return errScriptSourceEmpty
	}

	// Check if it's a http(s) URL
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		parsedURL, err := types.ParseURL(source)
		if err != nil {
			return fmt.Errorf("invalid URL %q: %w", source, err)
		}
		if parsedURL.Host == "" {
			return errScriptURLNoHost
		}
		return nil
	}

	// It's a file path, already checked to be non-empty above
	return nil
}
