package config

import (
	"errors"
	"os"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// ReadDocument reads a config as data, in the shape a write must preserve: keys
// the tool does not know stay in the map. A missing file is an empty document;
// an unparsable one is an error and must never be overwritten.
func ReadDocument(path string) (map[string]any, error) {
	body, err := os.ReadFile(path) //nolint:gosec // The config path is the caller's argument on purpose.
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, errs.Wrap(errs.Config, err, "read %s", path)
	}
	doc := map[string]any{}
	if err := toml.Unmarshal(body, &doc); err != nil {
		return nil, errs.Wrap(errs.Config, err, "parse %s", path)
	}
	return doc, nil
}

// SetValues applies "key=value" assignments and creates the intermediate tables
// they name. The batch applies completely or not at all, so a refused write
// never leaves a document half-changed.
func SetValues(doc map[string]any, assignments []string) error {
	return Location{}.SetValues(doc, assignments)
}

func (loc Location) SetValues(doc map[string]any, assignments []string) error {
	work := cloneDoc(doc)
	for _, raw := range assignments {
		key, value, err := parseAssignment(raw)
		if err != nil {
			return err
		}
		steps, err := loc.localSteps(doc, key)
		if err != nil {
			return err
		}
		if _, err := assign(work, key, "", steps, value); err != nil {
			return err
		}
	}
	replaceDoc(doc, work)
	return nil
}

// UnsetValue removes key and reports whether it was there. A missing key is not
// an error: `config unset` stays quiet on an already absent value.
func UnsetValue(doc map[string]any, key string) (bool, error) {
	return Location{}.UnsetValue(doc, key)
}

func (loc Location) UnsetValue(doc map[string]any, key string) (bool, error) {
	steps, err := loc.localSteps(doc, key)
	if err != nil {
		return false, err
	}
	_, found, err := cut(doc, key, "", steps)
	return found, err
}

// Only the first array is concatenated. Its elements keep their own nested indices.
func (loc Location) localSteps(doc map[string]any, key string) ([]keyStep, error) {
	steps, err := parseKey(key)
	imports, ok := doc["import"]
	if err != nil || !ok || loc.Path == "" || !strings.Contains(key, "[") || steps[0].name == "import" {
		return steps, err
	}
	base, err := MergeImports(loc, map[string]any{"import": imports})
	if err != nil {
		return nil, err
	}
	var node any = base
	for i, step := range steps {
		if step.array {
			items, _ := node.([]any)
			if step.index < len(items) {
				return nil, errs.New(errs.Usage, "%q belongs to an imported array; edit the source file", key)
			}
			steps[i].index -= len(items)
			break
		}
		table, _ := node.(map[string]any)
		node = table[step.name]
	}
	return steps, nil
}

// parseAssignment splits "key=value" at the first '=' and parses the value.
func parseAssignment(raw string) (key string, value any, err error) {
	key, text, ok := strings.Cut(raw, "=")
	if !ok {
		return "", nil, errs.New(errs.Usage, "assignment %q has no value", raw)
	}
	if key == "" {
		return "", nil, errs.New(errs.Usage, "assignment %q has an empty key", raw)
	}
	return key, parseScalar(text), nil
}

// parseScalar reads text as a TOML value and falls back to the raw text, so
// `token=abc` needs no quoting while `port=8080` becomes an integer. Tables and
// arrays are not scalars and stay text.
func parseScalar(text string) any {
	var doc map[string]any
	if err := toml.Unmarshal([]byte("v = "+text), &doc); err != nil {
		return text
	}
	switch value := doc["v"].(type) {
	case map[string]any, []any:
		return text
	default:
		return value
	}
}

// keyStep is one hop of a dotted key: a table name, or an array index.
type keyStep struct {
	name  string
	index int
	array bool
}

// parseKey turns "a.b[0].c" into steps, keeping dots inside a quoted segment.
func parseKey(key string) ([]keyStep, error) {
	segments, err := splitKey(key)
	if err != nil {
		return nil, err
	}
	var steps []keyStep
	for _, segment := range segments {
		segmentSteps, err := segmentSteps(segment, key)
		if err != nil {
			return nil, err
		}
		steps = append(steps, segmentSteps...)
	}
	return steps, nil
}

// splitKey splits a dotted key at dots outside quotes; quotes are removed.
// shortcut: a quoted segment cannot hold '[' or a lone quote itself, upgrade
// when a real key needs them.
func splitKey(key string) ([]string, error) {
	if key == "" {
		return nil, errs.New(errs.Usage, "empty config key")
	}
	var (
		segments []string
		current  strings.Builder
		quoted   bool
	)
	for i := 0; i < len(key); i++ {
		switch char := key[i]; {
		case char == '"':
			quoted = !quoted
		case char == '.' && !quoted:
			segments = append(segments, current.String())
			current.Reset()
		default:
			current.WriteByte(char)
		}
	}
	if quoted {
		return nil, errs.New(errs.Usage, "unterminated quote in key %q", key)
	}
	segments = append(segments, current.String())
	for _, segment := range segments {
		if segment == "" {
			return nil, errs.New(errs.Usage, "empty segment in key %q", key)
		}
	}
	return segments, nil
}

// segmentSteps splits one segment into its name and any array indices.
func segmentSteps(segment, key string) ([]keyStep, error) {
	open := strings.IndexByte(segment, '[')
	if open < 0 {
		return []keyStep{{name: segment}}, nil
	}
	var steps []keyStep
	if name := segment[:open]; name != "" {
		steps = append(steps, keyStep{name: name})
	}
	for rest := segment[open:]; rest != ""; {
		end := strings.IndexByte(rest, ']')
		if end < 0 {
			return nil, errs.New(errs.Usage, "unclosed array index in key %q", key)
		}
		index, err := strconv.Atoi(rest[1:end])
		if err != nil || index < 0 {
			return nil, errs.New(errs.Usage, "bad array index %q in key %q", rest[1:end], key)
		}
		steps = append(steps, keyStep{index: index, array: true})
		rest = rest[end+1:]
	}
	if len(steps) == 0 {
		return nil, errs.New(errs.Usage, "empty segment in key %q", key)
	}
	return steps, nil
}

// put assigns value at steps inside node and returns the replacement for node.
func assign(node any, key, prefix string, steps []keyStep, value any) (any, error) {
	head, tail := steps[0], steps[1:]
	switch container := node.(type) {
	case map[string]any:
		return assignTable(container, key, prefix, head, tail, value)
	case []any:
		return assignArray(container, key, prefix, head, tail, value)
	default:
		return nil, traversal(key, prefix)
	}
}

func assignTable(table map[string]any, key, prefix string, head keyStep, tail []keyStep, value any) (any, error) {
	if head.array {
		return nil, errs.New(errs.Usage, "cannot set %q: %s is a table, not an array", key, describe(prefix))
	}
	if len(tail) == 0 {
		table[head.name] = value
		return table, nil
	}
	child, ok := table[head.name]
	if !ok {
		if tail[0].array {
			return nil, errs.New(errs.Usage,
				"cannot set %q: array %s does not exist and arrays are never created", key, joinPath(prefix, head.name))
		}
		child = map[string]any{}
		table[head.name] = child
	}
	replaced, err := assign(child, key, joinPath(prefix, head.name), tail, value)
	if err != nil {
		return nil, err
	}
	table[head.name] = replaced
	return table, nil
}

func assignArray(array []any, key, prefix string, head keyStep, tail []keyStep, value any) (any, error) {
	if !head.array {
		return nil, errs.New(errs.Usage, "cannot set %q: %s is an array, not a table", key, prefix)
	}
	if head.index >= len(array) {
		return nil, errs.New(errs.Usage, "cannot set %q: index %d is out of range", key, head.index)
	}
	if len(tail) == 0 {
		array[head.index] = value
		return array, nil
	}
	replaced, err := assign(array[head.index], key, joinIndex(prefix, head.index), tail, value)
	if err != nil {
		return nil, err
	}
	array[head.index] = replaced
	return array, nil
}

// cut removes steps from node and returns the replacement for node.
func cut(node any, key, prefix string, steps []keyStep) (replacement any, found bool, err error) {
	head, tail := steps[0], steps[1:]
	switch container := node.(type) {
	case map[string]any:
		return cutTable(container, key, prefix, head, tail)
	case []any:
		return cutArray(container, key, prefix, head, tail)
	default:
		return nil, false, traversal(key, prefix)
	}
}

func cutTable(table map[string]any, key, prefix string, head keyStep, tail []keyStep) (replacement any, found bool, err error) {
	if head.array {
		return nil, false, errs.New(errs.Usage, "cannot unset %q: %s is a table, not an array", key, describe(prefix))
	}
	child, ok := table[head.name]
	if !ok {
		return table, false, nil
	}
	if len(tail) == 0 {
		delete(table, head.name)
		return table, true, nil
	}
	replaced, found, err := cut(child, key, joinPath(prefix, head.name), tail)
	if err != nil || !found {
		return table, found, err
	}
	table[head.name] = replaced
	return table, true, nil
}

func cutArray(array []any, key, prefix string, head keyStep, tail []keyStep) (replacement any, found bool, err error) {
	if !head.array {
		return nil, false, errs.New(errs.Usage, "cannot unset %q: %s is an array, not a table", key, prefix)
	}
	if head.index >= len(array) {
		return nil, false, errs.New(errs.Usage, "cannot unset %q: index %d is out of range", key, head.index)
	}
	if len(tail) == 0 {
		return append(array[:head.index:head.index], array[head.index+1:]...), true, nil
	}
	replaced, found, err := cut(array[head.index], key, joinIndex(prefix, head.index), tail)
	if err != nil || !found {
		return array, found, err
	}
	array[head.index] = replaced
	return array, true, nil
}

// traversal reports a key that walks into a scalar.
func traversal(key, prefix string) error {
	return errs.New(errs.Usage, "cannot walk %q through the scalar at %s", key, prefix)
}

// joinPath appends a table name to a message path.
func joinPath(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "." + name
}

// joinIndex appends an array index to a message path.
func joinIndex(prefix string, index int) string {
	return prefix + "[" + strconv.Itoa(index) + "]"
}

// describe names a walk position in a message, including the document root.
func describe(prefix string) string {
	if prefix == "" {
		return "the document root"
	}
	return prefix
}

// cloneDoc copies a document so a refused batch leaves the caller's map alone.
func cloneDoc(doc map[string]any) map[string]any {
	out := make(map[string]any, len(doc))
	for key, value := range doc {
		out[key] = cloneValue(value)
	}
	return out
}

func cloneValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneDoc(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = cloneValue(item)
		}
		return out
	default:
		return value
	}
}

// replaceDoc swaps the contents of doc for those of work.
func replaceDoc(doc, work map[string]any) {
	clear(doc)
	for key, value := range work {
		doc[key] = value
	}
}
