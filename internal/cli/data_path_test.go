package cli

import (
	"strings"
	"testing"
)

func TestSetDataPathNestsAndKeepsSiblings(t *testing.T) {
	data := map[string]any{}
	for _, pair := range [][2]string{{"a.b.c", "1"}, {"a.b.d", "2"}, {"a.e", "3"}, {"f", "4"}} {
		if err := setDataPath(data, pair[0], pair[1]); err != nil {
			t.Fatalf("%s: %v", pair[0], err)
		}
	}
	if got, want := toJSON(t, data), `{"a":{"b":{"c":"1","d":"2"},"e":"3"},"f":"4"}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestSetDataPathErrorsNameTheKeyOnOneLine(t *testing.T) {
	tests := []struct {
		name  string
		first string // set before, if any
		key   string
		want  string
	}{
		{"leading dot", "", ".a", `key ".a" has an empty segment`},
		{"trailing dot", "", "a.", `key "a." has an empty segment`},
		{"empty segment", "", "a..b", `key "a..b" has an empty segment`},
		{"object below a value", "a", "a.b.c", `"a" is both a value and an object`},
		{"deeper value below", "a.b", "a.b.c", `"a.b" is both a value and an object`},
		{"value on an object", "a.b", "a", `"a" is both a value and an object`},
		{"same path twice", "a.b", "a.b", `key "a.b" is given more than once`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := map[string]any{}
			if tt.first != "" {
				if err := setDataPath(data, tt.first, "x"); err != nil {
					t.Fatal(err)
				}
			}
			err := setDataPath(data, tt.key, "y")
			if err == nil || !strings.Contains(err.Error(), tt.want) || strings.Contains(err.Error(), "\n") {
				t.Errorf("got %v, want one line containing %s", err, tt.want)
			}
		})
	}
}
