package driver

import "testing"

// TestCHDecimalScale reads the scale out of the type names system.columns reports,
// nullable wrappers included.
func TestCHDecimalScale(t *testing.T) {
	for _, test := range []struct {
		databaseType string
		want         int
	}{
		{"Decimal(10, 2)", 2},
		{"Nullable(Decimal(10, 2))", 2},
		{"Decimal(38, 10)", 10},
		{"Decimal(9, 0)", 0},
		{"DateTime", -1},
		{"String", -1},
		{"Decimal", -1},
		{"Decimal(10)", -1},
	} {
		if got := chDecimalScale(test.databaseType); got != test.want {
			t.Errorf("chDecimalScale(%q) = %d, want %d", test.databaseType, got, test.want)
		}
	}
}

func TestDecimalAtScale(t *testing.T) {
	for _, test := range []struct {
		value any
		scale int
		want  any
	}{
		{"10.5", 2, "10.50"},
		{"5", 2, "5.00"},
		{"99.99", 2, "99.99"},
		{"250.75", 2, "250.75"},
		{nil, 2, nil},
		{"1.5", 0, "1.5"},
	} {
		if got := decimalAtScale(test.value, test.scale); got != test.want {
			t.Errorf("decimalAtScale(%v, %d) = %v, want %v", test.value, test.scale, got, test.want)
		}
	}
}
