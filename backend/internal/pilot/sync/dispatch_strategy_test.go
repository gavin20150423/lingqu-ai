package sync

import "testing"

func TestNormalizeDispatchStrategy(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "stable", input: "stable_first", want: "stable_first"},
		{name: "cost", input: "cost_first", want: "cost_first"},
		{name: "balanced", input: "balanced", want: "balanced"},
		{name: "trimmed", input: " balanced ", want: "balanced"},
		{name: "unknown defaults stable", input: "unexpected", want: "stable_first"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := normalizeDispatchStrategy(test.input); got != test.want {
				t.Fatalf("normalizeDispatchStrategy(%q) = %q, want %q", test.input, got, test.want)
			}
		})
	}
}
