package notify

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestGlobMatch(t *testing.T) {
	cases := []struct {
		pattern, value string
		want           bool
	}{
		{"acme", "acme", true},
		{"acme", "acme-eu", false},
		{"acme-*", "acme-eu", true},
		{"acme-*", "acme-", true},
		{"acme-*", "acme", false},
		{"*-eu", "acme-eu", true},
		{"*-eu", "acme-us", false},
		{"a*m*e", "acme", true},
		{"a*m*e", "ame", true},
		{"a*m*e", "acm", false},
		{"ab*ba", "aba", false},
		{"*", "", true},
		{"*", "anything", true},
	}
	for _, tc := range cases {
		if got := globMatch(tc.pattern, tc.value); got != tc.want {
			t.Errorf("globMatch(%q, %q) = %v, want %v", tc.pattern, tc.value, got, tc.want)
		}
	}
}

func TestEventTagsTakeEnvironmentAndReleaseFromTheEvent(t *testing.T) {
	got := EventTags(map[string]string{"customer": "acme", "environment": "spoofed", "release": "spoofed"}, "production", "")
	want := map[string]string{"customer": "acme", "environment": "production"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("EventTags = %v, want %v", got, want)
	}
}

func TestNormalizeTagFilters(t *testing.T) {
	filters, err := NormalizeTagFilters([]TagFilter{{Key: " customer ", Value: " acme-* "}})
	if err != nil || !reflect.DeepEqual(filters, []TagFilter{{Key: "customer", Value: "acme-*"}}) {
		t.Fatalf("NormalizeTagFilters = %v, %v", filters, err)
	}
	if empty, err := NormalizeTagFilters(nil); err != nil || empty == nil {
		t.Errorf("NormalizeTagFilters(nil) = %v, %v; want an empty slice", empty, err)
	}
	many := make([]TagFilter, MaxTagFilters+1)
	for index := range many {
		many[index] = TagFilter{Key: "k", Value: "v"}
	}
	for name, filters := range map[string][]TagFilter{
		"blank key":   {{Key: " ", Value: "v"}},
		"blank value": {{Key: "k", Value: ""}},
		"long value":  {{Key: "k", Value: strings.Repeat("v", maxTagFilterRunes+1)}},
		"too many":    many,
	} {
		if _, err := NormalizeTagFilters(filters); !errors.Is(err, ErrInvalidChannel) {
			t.Errorf("%s: NormalizeTagFilters = %v, want ErrInvalidChannel", name, err)
		}
	}
}

func TestPayloadTagsReadsBothShapesSentryAccepts(t *testing.T) {
	cases := map[string]struct {
		raw  string
		want map[string]string
	}{
		"object":           {`{"customer":"acme","shard":7,"beta":true,"nested":{"x":1},"":"blank"}`, map[string]string{"customer": "acme", "shard": "7", "beta": "true"}},
		"pairs":            {`[["customer","acme"],["shard",7],["broken"],["nested",{"x":1}]]`, map[string]string{"customer": "acme", "shard": "7"}},
		"absent":           {``, map[string]string{}},
		"neither shape":    {`"customer"`, map[string]string{}},
		"null tags member": {`null`, map[string]string{}},
	}
	for name, tc := range cases {
		if got := PayloadTags([]byte(tc.raw)); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: PayloadTags = %v, want %v", name, got, tc.want)
		}
	}
}
