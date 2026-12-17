// Package normalize provides a a function to process a JSON input and return it in
// normalized form.
package normalize

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"github.com/iancoleman/orderedmap"
)

const (
	dummyArrayWrapperKey = "x"
	enumKey              = "enum"
)

// Normalize takes JSON and returns normalized JSON.
//
// Normalization includes:
//   - Sorting keys according to the configured importance.
//   - Sorting enum values deterministically (alphabetically for strings).
//   - Consistent indentation.
func Normalize(jsonBytes []byte) ([]byte, error) {
	data, err := loadWithOrderedMaps(jsonBytes)
	if err != nil {
		return nil, err
	}

	lessFunc := func(a *orderedmap.Pair, b *orderedmap.Pair) bool {
		aImportance := getKeyImportance(a.Key(), a.Value())
		bImportance := getKeyImportance(b.Key(), b.Value())

		if aImportance == bImportance {
			return a.Key() < b.Key()
		}

		return aImportance > bImportance
	}

	deepSort(data, lessFunc)

	output, err := marshalIndentWithoutEscape(data, prefix, indentation)
	if err != nil {
		return nil, err
	}

	return output, nil
}

func loadWithOrderedMaps(jsonBytes []byte) (interface{}, error) {
	data := initOrderedMap()

	err := json.Unmarshal(jsonBytes, &data)

	// Unmarshalling fails if the top level element is an array
	if err == nil {
		return data, nil
	}

	arrayData, err := loadArrayToOrderedMap(jsonBytes)
	if err != nil {
		return nil, err
	}
	return arrayData, nil

}

// loadArrayToOrderedMap is a workaround for the fact that the orderedmap library
// does not support unmarshalling into an array.
//
// This functions adds a dummy key around the array and then removes it again.
func loadArrayToOrderedMap(jsonBytes []byte) (interface{}, error) {
	wrappedData := initOrderedMap()

	arrayBytes := []byte(fmt.Sprintf(`{"%s":%s}`, dummyArrayWrapperKey, jsonBytes))

	err := json.Unmarshal(arrayBytes, &wrappedData)
	if err != nil {
		return nil, err
	}

	data, ok := wrappedData.Get(dummyArrayWrapperKey)

	if !ok {
		return nil, fmt.Errorf("arrayWrapperKey not found")
	}

	return data, nil
}

func initOrderedMap() orderedmap.OrderedMap {
	data := orderedmap.New()
	data.SetEscapeHTML(false)
	return *data
}

func getKeyImportance(key string, value interface{}) int {
	usedKeyImportance := getKeyImportanceMap()

	for _, override := range getKeyImportanceMapOverrides() {
		if override.When(key, value) {
			usedKeyImportance = mergeMaps(usedKeyImportance, override.KeyImportance)
		}
	}

	importance, ok := usedKeyImportance[key]
	if !ok {
		return defaultKeyImportance
	}
	return importance
}

func mergeMaps(maps ...map[string]int) map[string]int {
	result := make(map[string]int)
	for _, m := range maps {
		for k, v := range m {
			result[k] = v
		}
	}
	return result
}

func deepSort(
	data interface{},
	lessFunc func(a *orderedmap.Pair, b *orderedmap.Pair) bool,
) {

	if o, ok := data.(orderedmap.OrderedMap); ok {
		o.Sort(lessFunc)
		for _, k := range o.Keys() {
			v, _ := o.Get(k)

			deepSort(v, lessFunc)
			if k == enumKey {
				if arr, ok := v.([]interface{}); ok {
					sortEnumValues(arr)
				}
			}
		}
	}
	if data, ok := data.([]interface{}); ok {
		for _, v := range data {
			deepSort(v, lessFunc)
		}
	}
}

func sortEnumValues(values []interface{}) {
	slices.SortFunc(values, compareEnumValues)
}

func enumValueRank(v interface{}) int {
	switch v.(type) {
	case nil:
		return 0
	case bool:
		return 1
	case float64:
		return 2
	case string:
		return 3
	case []interface{}:
		return 4
	case orderedmap.OrderedMap:
		return 5
	default:
		return 6
	}
}

func compareEnumValues(a, b interface{}) int {
	if rankCmp := cmp.Compare(enumValueRank(a), enumValueRank(b)); rankCmp != 0 {
		return rankCmp
	}

	switch av := a.(type) {
	case nil:
		return 0
	case bool:
		bv := b.(bool)
		if av == bv {
			return 0
		}
		if !av && bv {
			return -1
		}
		return 1
	case float64:
		return cmp.Compare(av, b.(float64))
	case string:
		return cmp.Compare(av, b.(string))
	default:
		ab, errA := marshalWithoutEscape(a)
		bb, errB := marshalWithoutEscape(b)
		if errA != nil || errB != nil {
			return cmp.Compare(fmt.Sprint(a), fmt.Sprint(b))
		}
		return bytes.Compare(ab, bb)
	}
}

func marshalIndentWithoutEscape(t interface{}, prefix, indent string) ([]byte, error) {
	marshalled, err := marshalWithoutEscape(t)

	if err != nil {
		return nil, err
	}

	var buffer bytes.Buffer
	err = json.Indent(&buffer, marshalled, prefix, indent)

	return buffer.Bytes(), err
}

func marshalWithoutEscape(t interface{}) ([]byte, error) {
	buffer := &bytes.Buffer{}
	encoder := json.NewEncoder(buffer)
	encoder.SetEscapeHTML(false)
	err := encoder.Encode(t)

	return buffer.Bytes(), err
}

func Verify(jsonBytes []byte) (bool, error) {
	normalized, err := Normalize(jsonBytes)
	if err != nil {
		return false, err
	}

	return reflect.DeepEqual(jsonBytes, normalized), nil
}
