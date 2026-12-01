package driver

import "strings"

// TypeClass values returned by TypeClass.
const (
	ClassNumeric  = "numeric"
	ClassBool     = "bool"
	ClassText     = "text"
	ClassTemporal = "temporal"
)

// TypeClass classifies a declared type by substring, so POINT and BIGINT both count
// as numeric. Dialects with catalog types can override.
func TypeClass(typ string) string {
	upper := strings.ToUpper(typ)
	for _, needle := range []string{"INT", "REAL", "FLOAT", "DOUBLE", "DECIMAL", "NUM"} {
		if strings.Contains(upper, needle) {
			return ClassNumeric
		}
	}
	switch {
	case strings.Contains(upper, "BOOL"):
		return ClassBool
	case strings.Contains(upper, "DATE"), strings.Contains(upper, "TIME"):
		return ClassTemporal
	}
	return ClassText
}
