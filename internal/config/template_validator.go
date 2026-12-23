package config

import (
	"fmt"
	"text/template"

	"go.aykhans.me/sarin/internal/sarin"
	"go.aykhans.me/sarin/internal/types"
)

// It can return the following errors:
//   - the text/template parse error
func validateTemplateString(value string, funcMap template.FuncMap) error {
	if value == "" {
		return nil
	}

	_, err := template.New("").Funcs(funcMap).Parse(value)
	return err
}

// validateTemplateList checks each value of a list field such as body[1].
func validateTemplateList(field string, values []string, funcMap template.FuncMap) []error {
	var errs []error

	for i, value := range values {
		if err := validateTemplateString(value, funcMap); err != nil {
			errs = append(errs, fieldError(fmt.Sprintf("%s[%d]", field, i), value, err))
		}
	}

	return errs
}

// validateTemplateKeyValues checks the keys and values of a field such as headers[0].value[1].
func validateTemplateKeyValues[T types.Param | types.Header | types.Cookie](field string, items []T, funcMap template.FuncMap) []error {
	var errs []error

	for itemIndex, item := range items {
		keyValue := types.KeyValue[string, []string](item)

		if err := validateTemplateString(keyValue.Key, funcMap); err != nil {
			errs = append(errs, fieldError(fmt.Sprintf("%s[%d].key", field, itemIndex), keyValue.Key, err))
		}

		for valueIndex, value := range keyValue.Value {
			if err := validateTemplateString(value, funcMap); err != nil {
				errs = append(errs, fieldError(fmt.Sprintf("%s[%d].value[%d]", field, itemIndex, valueIndex), value, err))
			}
		}
	}

	return errs
}

// ValidateTemplates parses every templated field, named by its YAML key.
// It returns one fieldError per template that does not parse.
func ValidateTemplates(config *Config) []error {
	// Create template function map using the same functions as sarin package
	// fileCache is nil because templates are only parsed here, not executed
	randSource := sarin.NewDefaultRandSource()
	funcMap := sarin.NewDefaultTemplateFuncMap(randSource, nil)

	bodyFuncMapData := &sarin.BodyTemplateFuncMapData{}
	bodyFuncMap := sarin.NewDefaultBodyTemplateFuncMap(randSource, bodyFuncMapData, nil)

	var errs []error

	if config.URL != nil {
		if err := validateTemplateString(config.URL.Path, funcMap); err != nil {
			// The path is quoted raw, since URL.String would escape the braces.
			errs = append(errs, fieldError("url", config.URL.Path, err))
		}
	}

	errs = append(errs, validateTemplateList("method", config.Methods, funcMap)...)
	errs = append(errs, validateTemplateKeyValues("params", config.Params, funcMap)...)
	errs = append(errs, validateTemplateKeyValues("headers", config.Headers, funcMap)...)
	errs = append(errs, validateTemplateKeyValues("cookies", config.Cookies, funcMap)...)
	errs = append(errs, validateTemplateList("body", config.Bodies, bodyFuncMap)...)
	errs = append(errs, validateTemplateList("values", config.Values, funcMap)...)

	return errs
}
