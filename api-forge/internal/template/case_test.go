package template

import "testing"

func TestToKebab(t *testing.T) {
	cases := []struct{ in, want string }{
		{"MyAPI", "my-api"},
		{"my_api", "my-api"},
		{"my-api", "my-api"},
		{"MyAPIName", "my-api-name"},
		{"foo_barBaz", "foo-bar-baz"},
		{"foo bar baz", "foo-bar-baz"},
		{"foo--bar", "foo-bar"},
		{"__x__", "x"},
		{"", ""},
		{"2fast", "2fast"}, // digit-leading kept as-is; not a valid project name
	}
	for _, c := range cases {
		got := toKebab(c.in)
		if got != c.want {
			t.Errorf("toKebab(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestToSnake(t *testing.T) {
	cases := []struct{ in, want string }{
		{"MyAPI", "my_api"},
		{"my-api", "my_api"},
		{"fooBar", "foo_bar"}, // fooBar has no separator before Bar's B → we still split
	}
	for _, c := range cases {
		got := toSnake(c.in)
		if got != c.want {
			t.Errorf("toSnake(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestToPascal(t *testing.T) {
	cases := []struct{ in, want string }{
		{"my-api", "MyApi"},
		{"my_api", "MyApi"},
		{"myapi", "Myapi"},
		{"my-API", "MyApi"},
		{"", ""},
	}
	for _, c := range cases {
		got := toPascal(c.in)
		if got != c.want {
			t.Errorf("toPascal(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestToCamel(t *testing.T) {
	cases := []struct{ in, want string }{
		{"my-api", "myApi"},
		{"my_api", "myApi"},
		{"myapi", "myapi"},
	}
	for _, c := range cases {
		got := toCamel(c.in)
		if got != c.want {
			t.Errorf("toCamel(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
