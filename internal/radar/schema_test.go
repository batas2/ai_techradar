package radar

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// The schema is what editors use for completion, so it drifting away from the
// Go structs would mislead authors silently. These tests keep the two in step
// without pulling in a JSON Schema library.

func loadSchema(t *testing.T) map[string]any {
	t.Helper()
	b, err := os.ReadFile(repoFile("schema", "radar.schema.json"))
	if err != nil {
		t.Fatalf("read schema: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("schema is not valid JSON: %v", err)
	}
	return doc
}

// jsonFieldNames returns the json tag names declared on a struct type.
func jsonFieldNames(t *testing.T, v any) []string {
	t.Helper()
	rt := reflect.TypeOf(v)
	var names []string
	for i := 0; i < rt.NumField(); i++ {
		tag := rt.Field(i).Tag.Get("json")
		if tag == "" || tag == "-" {
			continue
		}
		names = append(names, strings.Split(tag, ",")[0])
	}
	return names
}

func propertyNames(t *testing.T, node any, where string) map[string]bool {
	t.Helper()
	obj, ok := node.(map[string]any)
	if !ok {
		t.Fatalf("%s is not an object", where)
	}
	props, ok := obj["properties"].(map[string]any)
	if !ok {
		t.Fatalf("%s has no properties object", where)
	}
	out := map[string]bool{}
	for k := range props {
		out[k] = true
	}
	return out
}

func TestSchemaCoversEveryStructField(t *testing.T) {
	doc := loadSchema(t)
	defs, _ := doc["$defs"].(map[string]any)
	if defs == nil {
		t.Fatal("schema has no $defs")
	}

	cases := []struct {
		name  string
		value any
		node  any
	}{
		{"Radar", Radar{}, doc},
		{"Blip", Blip{}, defs["blip"]},
		{"Evidence", Evidence{}, defs["evidence"]},
		{"RingDoc", RingDoc{}, defs["ringMeaning"]},
	}

	for _, tc := range cases {
		if tc.name == "RingDoc" {
			// ringMeanings is declared inline on the document rather than as a
			// named definition, so reach it through the array items.
			radarProps := doc["properties"].(map[string]any)
			tc.node = radarProps["ringMeanings"].(map[string]any)["items"]
		}
		got := propertyNames(t, tc.node, tc.name)
		for _, field := range jsonFieldNames(t, tc.value) {
			if !got[field] {
				t.Errorf("schema is missing %s field %q", tc.name, field)
			}
		}
	}
}

func TestSchemaMatchesValidatorVocabularies(t *testing.T) {
	doc := loadSchema(t)
	defs := doc["$defs"].(map[string]any)

	enumAt := func(node any, prop string) []string {
		obj := node.(map[string]any)["properties"].(map[string]any)[prop].(map[string]any)
		raw, ok := obj["enum"].([]any)
		if !ok {
			t.Fatalf("%q has no enum", prop)
		}
		out := make([]string, len(raw))
		for i, v := range raw {
			out[i] = v.(string)
		}
		return out
	}

	cases := []struct {
		prop string
		node any
		want []string
	}{
		{"kind", defs["evidence"], Kinds},
		{"confidence", defs["blip"], Confidences},
		{"movement", defs["blip"], Movements},
	}
	for _, tc := range cases {
		got := enumAt(tc.node, tc.prop)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("schema enum for %q is %v, validator accepts %v", tc.prop, got, tc.want)
		}
	}
}

// $schema is accepted and ignored so authors can wire up editor completion.
func TestSchemaKeyIsAcceptedAndIgnored(t *testing.T) {
	const doc = `{"$schema":"../schema/radar.schema.json","title":"t","edition":1,
	              "quadrants":["A","B"],"rings":["R","S"],
	              "blips":[{"name":"n","ring":"R","quadrant":"A"}]}`
	rad, err := Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatalf("$schema should be accepted: %v", err)
	}
	if probs := rad.Validate(false); len(probs) > 0 {
		t.Errorf("$schema should not affect validation, got %v", probs)
	}
}
