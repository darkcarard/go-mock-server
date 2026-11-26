package template

import "testing"

func TestConvert_ValidValue_EmitsJSONValue(t *testing.T) {
	tests := []struct {
		filter Filter
		value  string
		want   string
	}{
		{FilterInt, "123", "123"},
		{FilterInt, "-0042", "-42"}, // covers: AC-019
		{FilterInt, "0", "0"},
		{FilterInt, "-9223372036854775808", "-9223372036854775808"},
		{FilterInt, "9223372036854775807", "9223372036854775807"},
		{FilterFloat, "9.5", "9.5"},
		{FilterFloat, "1.50", "1.50"},
		{FilterFloat, "-0", "-0"},
		{FilterFloat, "42", "42"},
		{FilterFloat, "1e308", "1e308"},
		{FilterFloat, "2.5E-3", "2.5E-3"},
		{FilterFloat, "1e-400", "1e-400"},                                 // underflows to 0 but is finite: emitted as received
		{FilterFloat, "1.7976931348623157e308", "1.7976931348623157e308"}, // largest float64
		{FilterBool, "true", "true"},
		{FilterBool, "false", "false"},
	}
	for _, tt := range tests {
		t.Run(tt.filter.String()+"/"+tt.value, func(t *testing.T) {
			got, ok := appendConverted([]byte("x:"), tt.value, tt.filter)
			if !ok {
				t.Fatalf("appendConverted(%q, %s) failed", tt.value, tt.filter)
			}
			if string(got) != "x:"+tt.want {
				t.Fatalf("appendConverted(%q, %s) = %q, want %q", tt.value, tt.filter, got, "x:"+tt.want)
			}
		})
	}
}

// covers: AC-016, AC-017, AC-018
func TestConvert_InvalidValue_Fails(t *testing.T) {
	tests := []struct {
		filter Filter
		value  string
	}{
		{FilterInt, "abc"},
		{FilterInt, "1.5"},
		{FilterInt, "+1"},
		{FilterInt, " 1"},
		{FilterInt, "1 "},
		{FilterInt, "9223372036854775808"},
		{FilterInt, "-9223372036854775809"},
		{FilterInt, ""},
		{FilterInt, "-"},
		{FilterInt, "1_000"},
		{FilterInt, "0x10"},
		{FilterFloat, "NaN"},
		{FilterFloat, "Inf"},
		{FilterFloat, "+Inf"},
		{FilterFloat, "1e999"},
		{FilterFloat, "1.7976931348623159e308"}, // just above the largest float64
		{FilterFloat, "-1.8e308"},
		{FilterFloat, ".5"},
		{FilterFloat, "5."},
		{FilterFloat, "01"},
		{FilterFloat, "+1"},
		{FilterFloat, "1e"},
		{FilterFloat, "0x1p3"},
		{FilterFloat, ""},
		{FilterBool, "True"},
		{FilterBool, "1"},
		{FilterBool, "yes"},
		{FilterBool, ""},
		{FilterNone, "x"},
	}
	for _, tt := range tests {
		t.Run(tt.filter.String()+"/"+tt.value, func(t *testing.T) {
			got, ok := appendConverted([]byte("x:"), tt.value, tt.filter)
			if ok {
				t.Fatalf("appendConverted(%q, %s) = %q, want failure", tt.value, tt.filter, got)
			}
			if string(got) != "x:" {
				t.Fatalf("appendConverted(%q, %s) changed dst to %q", tt.value, tt.filter, got)
			}
		})
	}
}
