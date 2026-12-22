package config

import (
	"errors"
	"os"
	"time"

	"go.aykhans.me/sarin/internal/types"
	utilsParse "go.aykhans.me/utils/parser"
)

var _ IParser = ConfigENVParser{}

type ConfigENVParser struct {
	envPrefix string
}

func NewConfigENVParser(envPrefix string) *ConfigENVParser {
	return &ConfigENVParser{envPrefix}
}

// Parse parses env arguments into a Config object.
// It returns one fieldError per bad variable, joined with errors.Join.
func (parser ConfigENVParser) Parse() (*Config, error) {
	var (
		config = &Config{}
		errs   []error
	)

	if showConfig := parser.getEnv("SHOW_CONFIG"); showConfig != "" {
		showConfigParsed, err := utilsParse.ParseString[bool](showConfig)
		if err != nil {
			errs = append(
				errs,
				fieldError(
					parser.getFullEnvName("SHOW_CONFIG"),
					showConfig,
					errors.New("expected true or false"),
				),
			)
		} else {
			config.ShowConfig = &showConfigParsed
		}
	}

	if configFile := parser.getEnv("CONFIG_FILE"); configFile != "" {
		config.Files = append(config.Files, *types.ParseConfigFile(configFile))
	}

	if concurrency := parser.getEnv("CONCURRENCY"); concurrency != "" {
		concurrencyParsed, err := utilsParse.ParseString[uint](concurrency)
		if err != nil {
			errs = append(
				errs,
				fieldError(
					parser.getFullEnvName("CONCURRENCY"),
					concurrency,
					errors.New("expected a whole number of 0 or more"),
				),
			)
		} else {
			config.Concurrency = &concurrencyParsed
		}
	}

	if requests := parser.getEnv("REQUESTS"); requests != "" {
		requestsParsed, err := utilsParse.ParseString[uint64](requests)
		if err != nil {
			errs = append(
				errs,
				fieldError(
					parser.getFullEnvName("REQUESTS"),
					requests,
					errors.New("expected a whole number of 0 or more"),
				),
			)
		} else {
			config.Requests = &requestsParsed
		}
	}

	if duration := parser.getEnv("DURATION"); duration != "" {
		durationParsed, err := utilsParse.ParseString[time.Duration](duration)
		if err != nil {
			errs = append(
				errs,
				fieldError(
					parser.getFullEnvName("DURATION"),
					duration,
					errors.New("expected a duration such as 10s or 1h30m"),
				),
			)
		} else {
			config.Duration = &durationParsed
		}
	}

	if logLevel := parser.getEnv("LOG_LEVEL"); logLevel != "" {
		config.LogLevel = new(logLevel)
	}

	if logFile := parser.getEnv("LOG_FILE"); logFile != "" {
		config.LogFile = new(logFile)
	}

	if progress := parser.getEnv("PROGRESS"); progress != "" {
		config.Progress = new(ConfigProgressType(progress))
	}

	if output := parser.getEnv("OUTPUT"); output != "" {
		config.Output = new(ConfigOutputType(output))
	}

	if dryRun := parser.getEnv("DRY_RUN"); dryRun != "" {
		dryRunParsed, err := utilsParse.ParseString[bool](dryRun)
		if err != nil {
			errs = append(
				errs,
				fieldError(
					parser.getFullEnvName("DRY_RUN"),
					dryRun,
					errors.New("expected true or false"),
				),
			)
		} else {
			config.DryRun = &dryRunParsed
		}
	}

	if urlEnv := parser.getEnv("URL"); urlEnv != "" {
		urlEnvParsed, err := types.ParseURL(urlEnv)
		if err != nil {
			errs = append(
				errs,
				fieldError(parser.getFullEnvName("URL"), urlEnv, err),
			)
		} else {
			config.URL = urlEnvParsed
		}
	}

	if method := parser.getEnv("METHOD"); method != "" {
		config.Methods = []string{method}
	}

	if body := parser.getEnv("BODY"); body != "" {
		config.Bodies = []string{body}
	}

	if param := parser.getEnv("PARAM"); param != "" {
		config.Params.Parse(param)
	}

	if header := parser.getEnv("HEADER"); header != "" {
		config.Headers.Parse(header)
	}

	if cookie := parser.getEnv("COOKIE"); cookie != "" {
		config.Cookies.Parse(cookie)
	}

	if proxy := parser.getEnv("PROXY"); proxy != "" {
		err := config.Proxies.Parse(proxy)
		if err != nil {
			errs = append(
				errs,
				fieldError(
					parser.getFullEnvName("PROXY"),
					proxy,
					err,
				),
			)
		}
	}

	if values := parser.getEnv("VALUES"); values != "" {
		config.Values = []string{values}
	}

	if timeout := parser.getEnv("TIMEOUT"); timeout != "" {
		timeoutParsed, err := utilsParse.ParseString[time.Duration](timeout)
		if err != nil {
			errs = append(
				errs,
				fieldError(
					parser.getFullEnvName("TIMEOUT"),
					timeout,
					errors.New("expected a duration such as 10s or 1h30m"),
				),
			)
		} else {
			config.Timeout = &timeoutParsed
		}
	}

	if maxResponseBody := parser.getEnv("MAX_RESPONSE_BODY"); maxResponseBody != "" {
		maxResponseBodyParsed, err := types.ParseByteSize(maxResponseBody)
		if err != nil {
			errs = append(
				errs,
				fieldError(
					parser.getFullEnvName("MAX_RESPONSE_BODY"),
					maxResponseBody,
					err,
				),
			)
		} else {
			config.MaxResponseBody = &maxResponseBodyParsed
		}
	}

	if insecure := parser.getEnv("INSECURE"); insecure != "" {
		insecureParsed, err := utilsParse.ParseString[bool](insecure)
		if err != nil {
			errs = append(
				errs,
				fieldError(
					parser.getFullEnvName("INSECURE"),
					insecure,
					errors.New("expected true or false"),
				),
			)
		} else {
			config.Insecure = &insecureParsed
		}
	}

	if lua := parser.getEnv("LUA"); lua != "" {
		config.Lua = []string{lua}
	}

	if js := parser.getEnv("JS"); js != "" {
		config.Js = []string{js}
	}

	if err := errors.Join(errs...); err != nil {
		return nil, err
	}

	return config, nil
}

func (parser ConfigENVParser) getFullEnvName(envName string) string {
	if parser.envPrefix == "" {
		return envName
	}
	return parser.envPrefix + "_" + envName
}

func (parser ConfigENVParser) getEnv(envName string) string {
	return os.Getenv(parser.getFullEnvName(envName))
}
