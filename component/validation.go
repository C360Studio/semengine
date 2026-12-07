package component

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"

	"github.com/c360studio/semengine/internal/keycase"
	"github.com/c360studio/semengine/pkg/errs"
)

// ConfigValidator provides secure validation for component configurations
type ConfigValidator struct {
	maxDepth     int
	maxArraySize int
	maxStringLen int
	maxJSONSize  int
}

// NewConfigValidator creates a validator with secure defaults
func NewConfigValidator() *ConfigValidator {
	return &ConfigValidator{
		maxDepth:     10,   // Prevent deeply nested JSON attacks
		maxArraySize: 1000, // Prevent memory exhaustion from huge arrays
		maxStringLen: MaxStringLength,
		maxJSONSize:  MaxJSONSize,
	}
}

// ValidateConfig performs comprehensive validation on raw JSON config
// This prevents injection attacks, resource exhaustion, and malformed input
func (v *ConfigValidator) ValidateConfig(rawConfig json.RawMessage) error {
	// Check JSON size first
	if len(rawConfig) > v.maxJSONSize {
		return errs.WrapInvalid(
			fmt.Errorf("config size %d exceeds maximum %d", len(rawConfig), v.maxJSONSize),
			"ConfigValidator", "ValidateConfig", "size check")
	}

	// Empty config is valid (components can have defaults)
	if len(rawConfig) == 0 {
		return nil
	}

	// Parse into any for deep validation
	var config any
	decoder := json.NewDecoder(strings.NewReader(string(rawConfig)))
	decoder.UseNumber() // Prevent float overflow attacks

	if err := decoder.Decode(&config); err != nil {
		return errs.WrapInvalid(err, "ConfigValidator", "ValidateConfig", "JSON parsing")
	}
	// Only whitespace may follow the value: a configuration pasted twice, or
	// with a stray token after it, is refused rather than half-read.
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("data after the first JSON value")
		}
		return errs.WrapInvalid(err, "ConfigValidator", "ValidateConfig", "trailing data check")
	}

	// Perform deep validation on the parsed structure
	if err := v.validateValue(config, 0); err != nil {
		return errs.Wrap(err, "ConfigValidator", "ValidateConfig", "deep validation")
	}

	return nil
}

// validateValue recursively validates a JSON value
func (v *ConfigValidator) validateValue(value any, depth int) error {
	// Check depth to prevent stack overflow
	if depth > v.maxDepth {
		return errs.WrapInvalid(
			fmt.Errorf("JSON depth %d exceeds maximum %d", depth, v.maxDepth),
			"ConfigValidator", "validateValue", "depth check")
	}

	switch val := value.(type) {
	case string:
		if len(val) > v.maxStringLen {
			return errs.WrapInvalid(
				fmt.Errorf("string length %d exceeds maximum %d", len(val), v.maxStringLen),
				"ConfigValidator", "validateValue", "string length check")
		}
		// Check for potential injection patterns
		if err := v.validateStringContent(val); err != nil {
			return err
		}

	case json.Number:
		// Validate number is within safe bounds
		if _, err := val.Int64(); err != nil {
			if _, err := val.Float64(); err != nil {
				return errs.WrapInvalid(err, "ConfigValidator", "validateValue", "number validation")
			}
		}

	case []any:
		if len(val) > v.maxArraySize {
			return errs.WrapInvalid(
				fmt.Errorf("array size %d exceeds maximum %d", len(val), v.maxArraySize),
				"ConfigValidator", "validateValue", "array size check")
		}
		// Recursively validate array elements
		for i, elem := range val {
			if err := v.validateValue(elem, depth+1); err != nil {
				return errs.Wrap(err, "ConfigValidator", "validateValue",
					fmt.Sprintf("array element %d", i))
			}
		}

	case map[string]any:
		// Validate all keys and values
		for key, val := range val {
			// Validate key
			if len(key) > v.maxStringLen {
				return errs.WrapInvalid(
					fmt.Errorf("key '%s' length exceeds maximum", key),
					"ConfigValidator", "validateValue", "key length check")
			}
			if err := v.validateStringContent(key); err != nil {
				return errs.Wrap(err, "ConfigValidator", "validateValue", "key validation")
			}
			// Recursively validate value
			if err := v.validateValue(val, depth+1); err != nil {
				return errs.Wrap(err, "ConfigValidator", "validateValue",
					fmt.Sprintf("object field '%s'", key))
			}
		}

	case bool, nil:
		// These types are always safe

	default:
		// Reject unexpected types
		return errs.WrapInvalid(
			fmt.Errorf("unexpected type %T in config", value),
			"ConfigValidator", "validateValue", "type check")
	}

	return nil
}

// validateStringContent checks for dangerous patterns in strings
func (v *ConfigValidator) validateStringContent(s string) error {
	// Check for null bytes (can cause issues in C bindings)
	if strings.Contains(s, "\x00") {
		return errs.WrapInvalid(
			fmt.Errorf("string contains null byte"),
			"ConfigValidator", "validateStringContent", "null byte check")
	}

	// Check for control characters (except common ones like \n, \r, \t)
	for _, r := range s {
		if r < 0x20 && r != '\n' && r != '\r' && r != '\t' {
			return errs.WrapInvalid(
				fmt.Errorf("string contains control character: 0x%02x", r),
				"ConfigValidator", "validateStringContent", "control character check")
		}
	}

	return nil
}

// ValidateFactoryConfig performs validation before passing to factory
// This is the main security gate for all component configurations
func ValidateFactoryConfig(rawConfig json.RawMessage) error {
	validator := NewConfigValidator()
	return validator.ValidateConfig(rawConfig)
}

// SafeUnmarshal decodes a component configuration into target, a non-nil
// pointer. It checks, in order: the target (nil, a nil pointer or a
// non-pointer is refused), the configuration (ValidateFactoryConfig), then
// decodes strictly, refusing a key the target does not define and data after
// the first value. Empty input returns at once, leaving the target's defaults
// and without calling Validate. After nonempty input decodes, a target that
// implements Validatable is validated last. Every refusal but Validate's own
// error is of the invalid class.
func SafeUnmarshal(rawConfig json.RawMessage, target any) error {
	if target == nil {
		return errs.WrapInvalid(errors.New("target is nil"),
			"ConfigValidator", "SafeUnmarshal", "target type check")
	}
	targetValue := reflect.ValueOf(target)
	if targetValue.Kind() != reflect.Ptr {
		return errs.WrapInvalid(
			fmt.Errorf("target must be a pointer, got %T", target),
			"ConfigValidator", "SafeUnmarshal", "target type check")
	}
	if targetValue.IsNil() {
		return errs.WrapInvalid(fmt.Errorf("target is a nil %T", target),
			"ConfigValidator", "SafeUnmarshal", "target type check")
	}

	if err := ValidateFactoryConfig(rawConfig); err != nil {
		return errs.Wrap(err, "ConfigValidator", "SafeUnmarshal", "config validation")
	}

	// Empty config is valid - target will have defaults
	if len(rawConfig) == 0 {
		return nil
	}

	if err := decodeStrict(rawConfig, target); err != nil {
		return errs.WrapInvalid(err, "ConfigValidator", "SafeUnmarshal", "JSON unmarshaling")
	}

	// Perform struct validation if target implements Validatable
	if validatable, ok := target.(Validatable); ok {
		if err := validatable.Validate(); err != nil {
			return errs.Wrap(err, "ConfigValidator", "SafeUnmarshal", "struct validation")
		}
	}

	return nil
}

// DecodeConfig decodes a component configuration into target, a non-nil
// pointer, for a factory or port declarer that applies defaults and validates
// after decoding. It refuses, with an error of the invalid class: a nil, nil
// pointer or non-pointer target; a key that matches a field's JSON name only in
// letter case, naming both spellings; a key the target does not define; a value
// of the wrong type; and data after the first value. An empty configuration
// leaves the target as it is.
//
// The letter-case check follows struct fields, pointers and map values. It does
// not look inside slices or arrays, an embedded struct's promoted fields, or a
// value that decodes itself, such as a port definition; there encoding/json
// matches a field name in any letter case, as it always has.
//
// DecodeConfig runs neither ValidateFactoryConfig, which CreateComponent and
// Declare run before a factory or declarer sees the configuration, nor
// Validate, which the caller runs once its defaults are applied. SafeUnmarshal
// is the decode that does both, in the order that suits a target with no
// defaults to apply.
func DecodeConfig(rawConfig json.RawMessage, target any) error {
	if target == nil {
		return errs.WrapInvalid(errors.New("target is nil"), "component", "DecodeConfig", "target type check")
	}
	targetValue := reflect.ValueOf(target)
	if targetValue.Kind() != reflect.Pointer || targetValue.IsNil() {
		return errs.WrapInvalid(fmt.Errorf("target must be a non-nil pointer, got %T", target),
			"component", "DecodeConfig", "target type check")
	}
	if len(bytes.TrimSpace(rawConfig)) == 0 {
		return nil
	}
	var document any
	if err := json.Unmarshal(rawConfig, &document); err == nil {
		if err := keycase.Check(document, targetValue.Type(), ""); err != nil {
			return errs.WrapInvalid(err, "component", "DecodeConfig", "key letter case")
		}
	}
	if err := decodeStrict(rawConfig, target); err != nil {
		return errs.WrapInvalid(err, "component", "DecodeConfig", "decode")
	}
	return nil
}

// Validatable interface for configs that can self-validate
type Validatable interface {
	Validate() error
}
