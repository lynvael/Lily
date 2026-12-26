package engines

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// ParamKind is the value type of an engine profile parameter.
type ParamKind string

const (
	ParamString  ParamKind = "string"
	ParamNumber  ParamKind = "number"
	ParamInteger ParamKind = "integer"
	ParamBoolean ParamKind = "boolean"
	ParamEnum    ParamKind = "enum"
)

// ParamOption is one allowed value of an enum parameter.
type ParamOption struct {
	Value string
	Label string
}

// ParamSpec declares one engine profile parameter.
type ParamSpec struct {
	Key      string
	Label    string
	Help     string
	Kind     ParamKind
	Required bool
	Default  any
	Enum     []ParamOption
	Min      *float64
	Max      *float64
	Step     *float64
}

// ProfileValidator checks engine-specific profile rules beyond parameter types.
type ProfileValidator func(Profile) error

// ErrInvalidProfileParams wraps every profile params validation failure.
var ErrInvalidProfileParams = errors.New("engines: invalid profile params")

// ValidateEndpointAndModel checks the fields every HTTP provider profile
// requires: a non-blank endpoint and model.
func ValidateEndpointAndModel(p Profile) error {
	if strings.TrimSpace(p.Endpoint) == "" {
		return fmt.Errorf("%w: endpoint is required", ErrInvalidProfileParams)
	}
	if strings.TrimSpace(p.Model) == "" {
		return fmt.Errorf("%w: model is required", ErrInvalidProfileParams)
	}
	return nil
}

// ValidateParams checks raw JSON params against specs. Empty, nil or null params
// are treated as an empty object; unknown keys, missing required keys and type
// mismatches are rejected. Defaults are not validated.
func ValidateParams(specs []ParamSpec, raw json.RawMessage) error {
	values, err := decodeParamsObject(raw)
	if err != nil {
		return err
	}
	byKey := make(map[string]ParamSpec, len(specs))
	for _, spec := range specs {
		byKey[spec.Key] = spec
	}

	unknown := []string{}
	for key := range values {
		if _, ok := byKey[key]; !ok {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return fmt.Errorf("%w: unknown parameter %q", ErrInvalidProfileParams, unknown[0])
	}

	for _, spec := range specs {
		value, present := values[spec.Key]
		if !present {
			if spec.Required {
				return fmt.Errorf("%w: %s: required parameter is missing", ErrInvalidProfileParams, spec.Key)
			}
			continue
		}
		if err := validateParamValue(spec, value); err != nil {
			return err
		}
	}
	return nil
}

func decodeParamsObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return map[string]json.RawMessage{}, nil
	}
	if trimmed[0] != '{' {
		return nil, fmt.Errorf("%w: params must be a JSON object", ErrInvalidProfileParams)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &values); err != nil {
		return nil, fmt.Errorf("%w: parse params: %v", ErrInvalidProfileParams, err)
	}
	if values == nil {
		values = map[string]json.RawMessage{}
	}
	return values, nil
}

func validateParamValue(spec ParamSpec, raw json.RawMessage) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return fmt.Errorf("%w: %s: invalid value: %v", ErrInvalidProfileParams, spec.Key, err)
	}

	switch spec.Kind {
	case ParamString:
		if _, ok := value.(string); !ok {
			return invalidTypeError(spec, "string")
		}
		return nil
	case ParamBoolean:
		if _, ok := value.(bool); !ok {
			return invalidTypeError(spec, "boolean")
		}
		return nil
	case ParamNumber:
		number, ok := value.(json.Number)
		if !ok {
			return invalidTypeError(spec, "number")
		}
		parsed, err := number.Float64()
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return invalidTypeError(spec, "number")
		}
		return validateRange(spec, parsed)
	case ParamInteger:
		number, ok := value.(json.Number)
		if !ok {
			return invalidTypeError(spec, "integer")
		}
		parsed, ok := parseInteger(number)
		if !ok {
			return invalidTypeError(spec, "integer")
		}
		return validateRange(spec, parsed)
	case ParamEnum:
		option, ok := value.(string)
		if !ok {
			return invalidTypeError(spec, "enum string")
		}
		for _, allowed := range spec.Enum {
			if allowed.Value == option {
				return nil
			}
		}
		return fmt.Errorf(
			"%w: %s: value %q is not an allowed option",
			ErrInvalidProfileParams,
			spec.Key,
			option,
		)
	default:
		return fmt.Errorf("%w: %s: unsupported parameter kind %q", ErrInvalidProfileParams, spec.Key, spec.Kind)
	}
}

func parseInteger(number json.Number) (float64, bool) {
	if integer, err := strconv.ParseInt(number.String(), 10, 64); err == nil {
		return float64(integer), true
	}
	parsed, err := number.Float64()
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || math.Trunc(parsed) != parsed {
		return 0, false
	}
	return parsed, true
}

func validateRange(spec ParamSpec, value float64) error {
	if spec.Min != nil && value < *spec.Min {
		return fmt.Errorf(
			"%w: %s: value %v is below minimum %v",
			ErrInvalidProfileParams,
			spec.Key,
			value,
			*spec.Min,
		)
	}
	if spec.Max != nil && value > *spec.Max {
		return fmt.Errorf(
			"%w: %s: value %v is above maximum %v",
			ErrInvalidProfileParams,
			spec.Key,
			value,
			*spec.Max,
		)
	}
	return nil
}

func invalidTypeError(spec ParamSpec, want string) error {
	return fmt.Errorf(
		"%w: %s: expected %s",
		ErrInvalidProfileParams,
		spec.Key,
		want,
	)
}
