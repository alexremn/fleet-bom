// SPDX-License-Identifier: Apache-2.0

package catalog_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	seeds "github.com/alexremn/fleet-bom/catalog"
	"github.com/alexremn/fleet-bom/internal/model"
)

type object struct {
	AdditionalProperties *bool                      `json:"additionalProperties"`
	Properties           map[string]json.RawMessage `json:"properties"`
	Required             []string                   `json:"required"`
}

type schema struct {
	object
	Defs struct {
		Rule     object
		Matcher  object
		Severity struct{ Enum []string }
	} `json:"$defs"`
}

func readSchema(t *testing.T) schema {
	t.Helper()
	data, err := seeds.FS.ReadFile("schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var s schema
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSchemaHasTheFieldsOfTheGoTypes(t *testing.T) {
	s := readSchema(t)
	for _, tt := range []struct {
		object object
		typ    reflect.Type
	}{
		{s.object, reflect.TypeFor[model.CatalogFile]()},
		{s.Defs.Rule, reflect.TypeFor[model.Rule]()},
		{s.Defs.Matcher, reflect.TypeFor[model.Matcher]()},
	} {
		var all, required []string
		for field := range tt.typ.Fields() {
			name, options, _ := strings.Cut(field.Tag.Get("yaml"), ",")
			if name == "-" {
				continue
			}
			all = append(all, name)
			if options != "omitempty" {
				required = append(required, name)
			}
		}
		var properties []string
		for name := range tt.object.Properties {
			properties = append(properties, name)
		}
		if !sameSet(properties, all) {
			t.Errorf("%s: properties %v, want %v", tt.typ.Name(), properties, all)
		}
		if !sameSet(tt.object.Required, required) {
			t.Errorf("%s: required %v, want %v", tt.typ.Name(), tt.object.Required, required)
		}
		if tt.object.AdditionalProperties == nil || *tt.object.AdditionalProperties {
			t.Errorf("%s: additionalProperties is not false", tt.typ.Name())
		}
	}
}

func TestSchemaListsTheValuesOfTheGoTypes(t *testing.T) {
	s := readSchema(t)
	enum := func(raw json.RawMessage) []string {
		var field struct{ Enum []string }
		if err := json.Unmarshal(raw, &field); err != nil {
			t.Fatal(err)
		}
		return field.Enum
	}
	for _, tt := range []struct {
		name      string
		got, want []string
	}{
		{"severity", s.Defs.Severity.Enum, texts(model.Severities)},
		{"category", enum(s.Defs.Rule.Properties["category"]), texts(model.Categories)},
		{"kind", enum(s.Defs.Matcher.Properties["kind"]), texts(model.Kinds)},
	} {
		if !slices.Equal(tt.got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, tt.got, tt.want)
		}
	}
}

func texts[T ~string](values []T) []string {
	var out []string
	for _, v := range values {
		out = append(out, fmt.Sprint(v))
	}
	return out
}

func sameSet(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}
