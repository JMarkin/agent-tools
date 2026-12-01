// Package format renders query results and schemas per the output contract agents parse.
package format

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
)

// Options selects how one result set is rendered.
type Options struct {
	Format   string
	Pretty   bool
	MaxBytes int // rendered bytes allowed; <=0 means unlimited
	Limit    int // rows requested; >0 makes the renderer report a truncated set
}

// Result is the rendered set plus a truncation note; empty note means nothing was cut.
type Result struct {
	Output string
	Note   string
}

// Rows renders rows as csv, tsv, json or jsonl.
func Rows(columns []string, rows [][]any, opts Options) (Result, error) {
	switch opts.Format {
	case "csv":
		return delimited(columns, rows, ',', opts), nil
	case "tsv":
		return delimited(columns, rows, '\t', opts), nil
	case "json":
		return jsonArray(columns, rows, opts), nil
	case "jsonl":
		return jsonLines(columns, rows, opts), nil
	}
	return Result{}, fmt.Errorf("unknown format: %s", opts.Format)
}

// Schema renders "users(id:INTEGER PK, name:TEXT FK->accounts.id)".
func Schema(table string, columns []driver.ColumnInfo) string {
	parts := make([]string, 0, len(columns))
	for _, column := range columns {
		part := column.Name + ":" + column.Type
		if column.IsPK {
			part += " PK"
		}
		if column.FK != "" {
			part += " FK->" + column.FK
		}
		parts = append(parts, part)
	}
	return table + "(" + strings.Join(parts, ", ") + ")"
}

// Value renders a cell the way Python str() does, None included, for the analytics commands.
func Value(value any) string {
	if value == nil {
		return "None"
	}
	if stamp, ok := value.(time.Time); ok {
		return compactTime(stamp)
	}
	return pyStr(value)
}

func delimited(columns []string, rows [][]any, delim byte, opts Options) Result {
	cutByLimit := cutRows(&rows, opts.Limit)
	var b strings.Builder
	writeRecord(&b, columns, delim)
	for i, row := range rows {
		fields := make([]string, len(row))
		for j, value := range row {
			fields[j] = textValue(value)
		}
		var line strings.Builder
		writeRecord(&line, fields, delim)
		if opts.MaxBytes > 0 && b.Len()+line.Len() > opts.MaxBytes {
			return Result{Output: trimRecords(b.String()), Note: budgetNote(i, len(rows))}
		}
		b.WriteString(line.String())
	}
	result := Result{Output: trimRecords(b.String())}
	if cutByLimit {
		result.Note = limitNote(len(rows))
	}
	return result
}

// textValue renders a csv/tsv cell: NULL gets its own marker, a midnight timestamp loses the
// zero time part.
func textValue(value any) string {
	if value == nil {
		return `\N`
	}
	if stamp, ok := value.(time.Time); ok {
		return compactTime(stamp)
	}
	return pyStr(value)
}

func compactTime(t time.Time) string {
	if t.Nanosecond() == 0 && t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0 {
		return t.Format("2006-01-02")
	}
	return pyTime(t)
}

// cutRows drops the probe row fetched to detect a truncated result set.
func cutRows(rows *[][]any, limit int) bool {
	if limit <= 0 || len(*rows) <= limit {
		return false
	}
	*rows = (*rows)[:limit]
	return true
}

func budgetNote(shown, total int) string {
	return fmt.Sprintf("note:rows %d/%d (budget)", shown, total)
}

func limitNote(shown int) string {
	return fmt.Sprintf("note:rows %d+ (limit)", shown)
}

func trimRecords(records string) string {
	return strings.TrimRight(records, "\n")
}

// writeRecord quotes only what Python's QUOTE_MINIMAL quotes: delimiter, quote or newline.
func writeRecord(b *strings.Builder, fields []string, delim byte) {
	for i, field := range fields {
		if i > 0 {
			b.WriteByte(delim)
		}
		if strings.IndexByte(field, delim) >= 0 || strings.ContainsAny(field, "\"\n") {
			b.WriteByte('"')
			b.WriteString(strings.ReplaceAll(field, `"`, `""`))
			b.WriteByte('"')
			continue
		}
		b.WriteString(field)
	}
	b.WriteByte('\n')
}

func jsonArray(columns []string, rows [][]any, opts Options) Result {
	if len(rows) == 0 {
		return Result{Output: "[]"}
	}
	indent := ""
	if opts.Pretty {
		indent = "  "
	}
	results := jsonObjects(columns, rows, opts, indent)
	note := results.note(len(rows))
	if len(results.objects) == 0 {
		return Result{Output: "[]", Note: note}
	}
	if opts.Pretty {
		return Result{Output: "[\n" + strings.Join(results.objects, ",\n") + "\n]", Note: note}
	}
	return Result{Output: "[" + strings.Join(results.objects, ",") + "]", Note: note}
}

func jsonLines(columns []string, rows [][]any, opts Options) Result {
	results := jsonObjects(columns, rows, opts, "")
	return Result{Output: strings.Join(results.objects, "\n"), Note: results.note(len(rows))}
}

// jsonObjects renders as many row objects as the budget allows, after applying the limit probe.
type jsonResults struct {
	objects  []string
	limitCut bool
	budgetAt int // index of the first dropped row; -1 when the budget was enough
}

func jsonObjects(columns []string, rows [][]any, opts Options, indent string) jsonResults {
	results := jsonResults{limitCut: cutRows(&rows, opts.Limit), budgetAt: -1}
	used := 0
	for i, row := range rows {
		object := jsonObject(columns, row, indent, opts.Pretty)
		if opts.MaxBytes > 0 && used+len(object) > opts.MaxBytes {
			results.budgetAt = i
			break
		}
		used += len(object) + 2 // separator plus envelope slack
		results.objects = append(results.objects, object)
	}
	return results
}

// note reports the truncation the agent must see; the budget is the more interesting cut.
func (r jsonResults) note(total int) string {
	if r.budgetAt >= 0 {
		return budgetNote(len(r.objects), total)
	}
	if r.limitCut {
		return limitNote(total)
	}
	return ""
}

// jsonObject mirrors dict(zip(columns, row)): duplicate names keep the first slot, last value.
func jsonObject(columns []string, row []any, indent string, pretty bool) string {
	keys := make([]string, 0, len(columns))
	values := make(map[string]any, len(columns))
	for i, key := range columns {
		if i >= len(row) {
			break
		}
		if _, ok := values[key]; !ok {
			keys = append(keys, key)
		}
		values[key] = row[i]
	}
	if len(keys) == 0 {
		return "{}"
	}

	var b strings.Builder
	if !pretty {
		b.WriteByte('{')
		for i, key := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(jsonString(key))
			b.WriteByte(':')
			b.WriteString(jsonValue(values[key]))
		}
		b.WriteByte('}')
		return b.String()
	}

	b.WriteString(indent + "{\n")
	for i, key := range keys {
		b.WriteString(indent + "  " + jsonString(key) + ": " + jsonValue(values[key]))
		if i < len(keys)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	b.WriteString(indent + "}")
	return b.String()
}

func jsonValue(value any) string {
	switch v := value.(type) {
	case nil:
		return "null"
	case bool:
		return jsonBool(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case int:
		return strconv.Itoa(v)
	case float64:
		return jsonFloat(v)
	case float32:
		return jsonFloat(float64(v))
	case time.Time:
		return jsonString(pyTime(v))
	default:
		return jsonString(jsonText(v))
	}
}

func jsonBool(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

// jsonText renders the string-ish leftovers of the type switch.
func jsonText(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case []byte:
		return string(v)
	default:
		return fmt.Sprint(v)
	}
}

func jsonFloat(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	return pyFloat(f)
}

var jsonEscapes = map[rune]string{
	'"':  `\"`,
	'\\': `\\`,
	'\n': `\n`,
	'\r': `\r`,
	'\t': `\t`,
	'\b': `\b`,
	'\f': `\f`,
}

// jsonString escapes like json.dumps with ensure_ascii=True: everything outside printable ASCII.
func jsonString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		if escape, ok := jsonEscapes[r]; ok {
			b.WriteString(escape)
			continue
		}
		if r < 0x20 || r > 0x7e {
			writeUnicodeEscape(&b, r)
			continue
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	return b.String()
}

func writeUnicodeEscape(b *strings.Builder, r rune) {
	if r > 0xffff {
		r -= 0x10000
		fmt.Fprintf(b, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
		return
	}
	fmt.Fprintf(b, `\u%04x`, r)
}

// pyStr renders a value with Python str() semantics, which csv/tsv output relies on.
func pyStr(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case []byte:
		return string(v)
	case bool:
		if v {
			return "True"
		}
		return "False"
	case float64:
		return pyFloat(v)
	case float32:
		return pyFloat(float64(v))
	case time.Time:
		return pyTime(v)
	default:
		return fmt.Sprint(v)
	}
}

// pyFloat matches Python float repr: shortest digits, fixed form unless decpt <= -4 or > 16.
func pyFloat(f float64) string {
	if special, ok := pySpecialFloat(f); ok {
		return special
	}
	sign, digits, decpt, ok := floatParts(f)
	if !ok {
		return strconv.FormatFloat(f, 'e', -1, 64)
	}
	if decpt <= -4 || decpt > 16 {
		return pyScientific(sign, digits, decpt)
	}
	return pyFixed(sign, digits, decpt)
}

func pySpecialFloat(f float64) (string, bool) {
	switch {
	case math.IsNaN(f):
		return "nan", true
	case math.IsInf(f, 1):
		return "inf", true
	case math.IsInf(f, -1):
		return "-inf", true
	}
	return "", false
}

// floatParts splits the shortest exponent form into sign, digits and decimal point.
func floatParts(f float64) (sign, digits string, decpt int, ok bool) {
	shortest := strconv.FormatFloat(f, 'e', -1, 64)
	e := strings.IndexByte(shortest, 'e')
	exp, err := strconv.Atoi(shortest[e+1:])
	if err != nil {
		return "", "", 0, false
	}
	digits = strings.Replace(shortest[:e], ".", "", 1)
	if strings.HasPrefix(digits, "-") {
		sign, digits = "-", digits[1:]
	}
	return sign, digits, exp + 1, true
}

func pyScientific(sign, digits string, decpt int) string {
	scientific := sign + digits[:1]
	if len(digits) > 1 {
		scientific += "." + digits[1:]
	}
	return scientific + "e" + exponent(decpt-1)
}

func pyFixed(sign, digits string, decpt int) string {
	switch {
	case decpt <= 0:
		return sign + "0." + strings.Repeat("0", -decpt) + digits
	case len(digits) <= decpt:
		return sign + digits + strings.Repeat("0", decpt-len(digits)) + ".0"
	default:
		return sign + digits[:decpt] + "." + digits[decpt:]
	}
}

func exponent(exp int) string {
	sign := "+"
	if exp < 0 {
		sign, exp = "-", -exp
	}
	digits := strconv.Itoa(exp)
	if len(digits) < 2 {
		digits = "0" + digits
	}
	return sign + digits
}

// pyTime matches datetime.__str__: microseconds only when non-zero.
func pyTime(t time.Time) string {
	if t.Nanosecond() == 0 {
		return t.Format("2006-01-02 15:04:05")
	}
	return t.Format("2006-01-02 15:04:05.000000")
}
