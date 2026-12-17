package tracker

import "testing"

func TestTextAtFollowsAJSONPointer(t *testing.T) {
	document := []byte(`{"id":12345678901234567890,"data":{"tasks":[{"key":" NT-1 "}],"a/b":{"c~d":"escaped"}},"flag":true,"":"empty"}`)
	for pointer, want := range map[string]string{
		"/id":               "12345678901234567890",
		"/data/tasks/0/key": "NT-1",
		"/data/a~1b/c~0d":   "escaped",
		"/":                 "empty",
		"/data/tasks/1/key": "",
		"/data/tasks/x":     "",
		"/data/tasks":       "",
		"/flag":             "",
		"/id/deeper":        "",
		"/missing":          "",
		"id":                "",
		"/data/a~2b":        "",
	} {
		if got := textAt(document, pointer); got != want {
			t.Errorf("textAt(%q) = %q, want %q", pointer, got, want)
		}
	}
	if got := textAt([]byte("<html>"), "/id"); got != "" {
		t.Errorf("textAt of a page = %q", got)
	}
}
