package q3

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/task"
)

// Only host-owned fields are projected here. The original JSON is passed
// unchanged to approval and execution, including nested MCP inputs.
type toolArguments struct {
	Principle, Command                      string
	Content                                 string
	NewContent                              string `json:"new_content"`
	WorkID                                  string `json:"work_id"`
	FactID                                  string `json:"fact_id"`
	NextAction                              string `json:"next_action"`
	NextWork                                string `json:"next_work"`
	ExpectedRevision                        *int   `json:"expected_revision"`
	Description, Result, Fact, Source       string
	Objective, Outcome, Summary, Reply      string
	Key, Value, Quote, Basis                string
	Question, Kind, Query, ID, Path, Cursor string

	StartAnchor string `json:"start_anchor"`
	EndAnchor   string `json:"end_anchor"`
	StartLine   int    `json:"start_line"`
	EndLine     int    `json:"end_line"`
}

func validateToolArguments(fn llm.FunctionDefinition, raw string) (toolArguments, error) {
	var arg toolArguments
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &fields) != nil || fields == nil {
		return arg, fmt.Errorf("%s requires a JSON object matching its parameters", fn.Name)
	}
	if strings.HasPrefix(fn.Name, "mcp_") {
		return arg, validateMCP(fn.Parameters, raw)
	}
	props, hasProps := fn.Parameters["properties"].(object)
	required, hasRequired := fn.Parameters["required"].([]string)
	if !hasProps || !hasRequired {
		return arg, fmt.Errorf("%s has an invalid built-in tool definition", fn.Name)
	}
	for _, key := range required {
		if _, ok := fields[key]; !ok {
			if fn.Name == "remember" && key == "key" {
				return arg, errMemoryKey
			}
			return arg, fmt.Errorf("%s requires %s. Provide all of %s", fn.Name, key, strings.Join(required, ", "))
		}
	}
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		def, ok := props[key].(object)
		if !ok {
			return arg, fmt.Errorf("%s has an unknown argument. Use only %s", fn.Name, strings.Join(slices.Sorted(maps.Keys(props)), ", "))
		}
		if err := validateField(fn.Name, key, def, fields[key], slices.Contains(required, key)); err != nil {
			return arg, err
		}
	}
	if err := json.Unmarshal([]byte(raw), &arg); err != nil {
		return arg, fmt.Errorf("invalid %s arguments. Check field types", fn.Name)
	}
	switch fn.Name {
	case "edit_file", "response_edit":
		_, _, _, _, err := task.ParseEditAnchors(arg.StartAnchor, arg.EndAnchor)
		return arg, err
	case "read_file", "response_read":
		if arg.StartLine < 0 || arg.EndLine < 0 || arg.EndLine > 0 && arg.EndLine < arg.StartLine {
			return arg, fmt.Errorf("%s expects a 1-based range with end_line at or after start_line. Omit end_line to read to the end", fn.Name)
		}
	case "search_files":
		return arg, task.ValidateFileSearch(raw)
	case "loom_read", "loom_inspect", "loom_eval":
		id := task.NormalizeLoomID(arg.ID)
		if _, err := hex.DecodeString(id); len(id) != 32 || err != nil {
			return arg, errors.New("use the 32-hex artifact ID or loom:// URI from the original tool result")
		}
	case "get_skill_resource":
		cursor, err := strconv.Atoi(arg.Cursor)
		if !filepath.IsLocal(arg.Path) || (arg.Cursor != "" && (err != nil || cursor < 0)) {
			return arg, errors.New("get_skill_resource requires a relative path inside the skill directory and a nonnegative character cursor as a string")
		}
	}
	return arg, nil
}

// Built-in tools have a flat schema. Check integer decoding as the Go
// handlers do, and distinguish intentionally empty file contents from null.
func validateField(name, key string, def object, data json.RawMessage, required bool) error {
	invalid := func() error {
		if values, ok := def["enum"].([]string); ok {
			if name == "remember" && key == "key" {
				return errMemoryKey
			}
			return fmt.Errorf("%s.%s must be one of %s", name, key, strings.Join(values, ", "))
		}
		return fmt.Errorf("%s.%s must have type %s", name, key, def["type"])
	}
	if string(data) == "null" {
		return invalid()
	}
	switch def["type"] {
	case "string":
		var v string
		if json.Unmarshal(data, &v) != nil {
			return invalid()
		}
		if values, ok := def["enum"].([]string); ok && !slices.Contains(values, v) {
			return invalid()
		}
		if required && strings.TrimSpace(v) == "" {
			switch key {
			case "content", "new_content", "reply", "cursor", "pattern":
			default:
				return fmt.Errorf("%s.%s must be nonempty", name, key)
			}
		}
	case "integer":
		n, err := strconv.Atoi(string(data))
		if err != nil {
			return invalid()
		}
		if minVal, ok := def["minimum"].(int); ok && n < minVal {
			return fmt.Errorf("%s.%s must be at least %d", name, key, minVal)
		}
		if maxVal, ok := def["maximum"].(int); ok && n > maxVal {
			return fmt.Errorf("%s.%s must be at most %d", name, key, maxVal)
		}
	case "boolean":
		if string(data) != "true" && string(data) != "false" {
			return invalid()
		}
	case "array":
		var args []*string
		if json.Unmarshal(data, &args) != nil || slices.Contains(args, nil) {
			return fmt.Errorf("%s.%s must be an array of strings", name, key)
		}
	default:
		return errors.New("unsupported built-in tool field type")
	}
	return nil
}

// Resolve only the schema supplied by the server. No external schema loader
// and no values or server-controlled error text in the model-facing message.
func validateMCP(params object, raw string) error {
	var schema jsonschema.Schema
	if err := json.Unmarshal(promptJSON(params), &schema); err != nil {
		return errors.New("invalid MCP input schema. Check the server tool definition")
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		return errors.New("MCP input schema could not be resolved locally. Check the server tool definition")
	}
	var args object
	if json.Unmarshal([]byte(raw), &args) != nil || resolved.Validate(args) != nil {
		return errors.New("invalid MCP arguments. Check the tool's required fields, types and allowed values")
	}
	return nil
}
