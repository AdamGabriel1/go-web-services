package tui

import "testing"

func TestValidName(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"my", true},
		{"my-api", true},
		{"my-api-2", true},
		{"ab", true},
		{"abc123", true},
		{"", false},
		{"a", false},                // too short (1 char)
		{"Bad", false},              // uppercase
		{"my_api", false},           // underscore
		{"-my", false},              // leading dash
		{"my-", false},              // trailing dash
		{"my--api", false},          // double dash
		{"x" + strings_70(), false}, // too long
	}
	for _, c := range cases {
		got := validName(c.in)
		if got != c.want {
			t.Errorf("validName(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func strings_70() string {
	b := make([]byte, 70)
	for i := range b {
		b[i] = 'a'
	}
	return string(b)
}
