// Copyright (c) 2026, WSO2 LLC. (http://www.wso2.com).
//
// WSO2 LLC. licenses this file to you under the Apache License,
// Version 2.0 (the "License"); you may not use this file except
// in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied.  See the License for the
// specific language governing permissions and limitations
// under the License.

package native

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ballerina-nutcracker/ballerina/decimal"
	"github.com/ballerina-nutcracker/ballerina/platform/pal"
	"github.com/ballerina-nutcracker/ballerina/runtime/extern"
	"github.com/ballerina-nutcracker/ballerina/semtypes"
	"github.com/ballerina-nutcracker/ballerina/values"
)

func matchTestContext() *extern.Context {
	env := extern.InitEnv(pal.Platform{}, semtypes.CreateTypeEnv(), nil, extern.DispatchHandles{}, extern.MetadataHandles{})
	return extern.CreateContext(env)
}

func mapping(kv ...any) *values.Map {
	var entries []values.MapEntry
	for i := 0; i < len(kv); i += 2 {
		entries = append(entries, values.MapEntry{Key: kv[i].(string), Value: kv[i+1]})
	}
	return values.NewMap(semtypes.Mapping, &semtypes.MappingAtomicInner, false, entries)
}

func list(items ...values.BalValue) *values.List {
	return values.NewList(semtypes.List, &semtypes.ListAtomicInner, false, nil, 0, items)
}

func newTestMatcher(table *matcherTable, description string, m matcher) *values.Object {
	return values.NewObject(semtypes.Object,
		map[string]values.BalValue{matcherDescription: description, matcherIDField: table.add(m)},
		map[string]string{"init": matcherInitKey}, nil, nil)
}

func mismatchesOf(t *testing.T, table *matcherTable, actual, expected values.BalValue) []mismatch {
	t.Helper()
	c := &comparison{renderer: newRenderer(matchTestContext()), matchers: table}
	c.compare(actual, expected, rootPath)
	return c.mismatches
}

func TestCompare(t *testing.T) {
	table := &matcherTable{}
	anyString := newTestMatcher(table, "any string", matcher{kind: matchAnyString})
	anyInt := newTestMatcher(table, "any int", matcher{kind: matchAnyInt})
	anyUUID := newTestMatcher(table, "any UUID", matcher{kind: matchAnyUUID})
	containsBob := newTestMatcher(table, "a list containing a match",
		matcher{kind: matchContains, pattern: mapping("name", "bob")})
	ofString := newTestMatcher(table, "a value of type string", matcher{kind: matchOfType, typ: semtypes.String})
	other := values.NewObject(semtypes.Object, nil, nil, nil, nil)
	two, _ := decimal.FromString("2")

	tests := []struct {
		name     string
		actual   values.BalValue
		expected values.BalValue
		want     []mismatch
	}{
		{"extra fields ignored", mapping("a", int64(1), "b", "x"), mapping("a", int64(1)), nil},
		{"missing field", mapping("a", int64(1)), mapping("b", "x"), []mismatch{{"$.b", `"x"`, fieldMissing}}},
		{"nested field", mapping("a", mapping("b", "y")), mapping("a", mapping("b", "x")), []mismatch{{"$.a.b", `"x"`, `"y"`}}},
		{"not a mapping", int64(1), mapping("a", int64(1)), []mismatch{{"$", "a mapping", "1"}}},
		{"lists pairwise", list(int64(1), "x"), list(int64(1), "y"), []mismatch{{"$[1]", `"y"`, `"x"`}}},
		{"list length", list(int64(1)), list(int64(1), int64(2)), []mismatch{{"$", "a list of 2", "[1]"}}},
		{"decimal matches int", two, int64(2), nil},
		{"decimal matches float", two, 2.0, nil},
		{"int matches float", int64(2), 2.0, nil},
		{"int differs", int64(3), int64(2), []mismatch{{"$", "2", "3"}}},
		{"anyString", mapping("id", "a"), mapping("id", anyString), nil},
		{"anyString fails", mapping("id", int64(1)), mapping("id", anyString), []mismatch{{"$.id", "any string", "1"}}},
		{"anyString missing", mapping(), mapping("id", anyString), []mismatch{{"$.id", "any string", fieldMissing}}},
		{"matcher in expected list fails", list("a", int64(1)), list(anyString, anyString),
			[]mismatch{{"$[1]", "any string", "1"}}},
		{"nested matcher shown by description", mapping(), mapping("a", list(anyString, anyInt)),
			[]mismatch{{"$.a", "[any string,any int]", fieldMissing}}},
		{"anyInt", int64(5), anyInt, nil},
		{"anyUuid", "123e4567-e89b-12d3-a456-426614174000", anyUUID, nil},
		{"anyUuid fails", "nope", anyUUID, []mismatch{{"$", "any UUID", `"nope"`}}},
		{"contains", list(mapping("name", "amy"), mapping("name", "bob", "age", int64(3))), containsBob, nil},
		{"contains fails", list(mapping("name", "amy")), containsBob, []mismatch{{"$", "a list containing a match", `[{"name":"amy"}]`}}},
		{"ofType", "s", ofString, nil},
		{"ofType fails", int64(1), ofString, []mismatch{{"$", "a value of type string", "1"}}},
		{"error by message", values.NewErrorWithMessage("boom"), values.NewErrorWithMessage("boom"), nil},
		{"error message differs", values.NewErrorWithMessage("boom"), values.NewErrorWithMessage("bang"),
			[]mismatch{{"$", `error("bang")`, `error("boom")`}}},
		{"object by identity", other, other, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := mismatchesOf(t, table, tt.actual, tt.expected)
			if !slices.Equal(got, tt.want) {
				t.Fatalf("mismatches = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestCompareObjectWithoutView(t *testing.T) {
	table := &matcherTable{}
	got := mismatchesOf(t, table, values.NewObject(semtypes.Object, nil, nil, nil, nil), mapping("a", int64(1)))
	if len(got) != 1 || !strings.HasSuffix(got[0].actual, "has no view; compared by identity") {
		t.Fatalf("mismatches = %+v", got)
	}
}

func TestRenderIndented(t *testing.T) {
	cyclic := list(int64(1))
	ctx := matchTestContext()
	cyclic.Append(ctx.TypeCtx(), cyclic)
	tests := []struct {
		name  string
		value values.BalValue
		want  string
	}{
		{"scalar", "x", `"x"`},
		{"empty", mapping("m", mapping(), "l", list()), "{\n  \"m\": {},\n  \"l\": []\n}"},
		{"nested", mapping("a", list(int64(1), mapping("b", true))),
			"{\n  \"a\": [\n    1,\n    {\n      \"b\": true\n    }\n  ]\n}"},
		{"cycle", cyclic, "[\n  1,\n  [...]\n]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := newRenderer(ctx).indented(tt.value); got != tt.want {
				t.Fatalf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestFormatMismatches(t *testing.T) {
	got := formatMismatches("assertion failed", []mismatch{
		{"$.status", "201", "400"},
		{"$.body.status", `"PENDING"`, fieldMissing},
	}, `{"status":400}`)
	want := "assertion failed: 2 mismatches\n" +
		"  $.status       expected 201        actual 400\n" +
		"  $.body.status  expected \"PENDING\"  actual field missing\n" +
		"actual:\n" +
		"  {\"status\":400}"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestFormatMismatchesOmitsLongActual(t *testing.T) {
	long := strings.Repeat("line\n", maxActualLines) + "line"
	got := formatMismatches("m", []mismatch{{"$", "1", "2"}}, long)
	if got != "m: 1 mismatch\n  $  expected 1  actual 2" {
		t.Fatalf("got %q", got)
	}
}

func TestMatcherTableConcurrentUse(t *testing.T) {
	table := &matcherTable{}
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			id := table.add(matcher{kind: matchAnyInt})
			if table.get(id).kind != matchAnyInt {
				t.Error("entry changed")
			}
		})
	}
	wg.Wait()
	if len(table.entries) != 50 {
		t.Fatalf("table has %d entries, want 50", len(table.entries))
	}
}
