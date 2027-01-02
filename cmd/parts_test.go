// SPDX-License-Identifier: MIT

package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/otfabric/ethernetipctl/internal/format"
	"github.com/otfabric/ethernetipctl/internal/types"
)

// filled returns a result of the type of v, as a pointer, with n items in each list of its own
// and a few in those below.
func filled(v any, n int) any {
	p := reflect.New(reflect.TypeOf(v))
	k := 0
	fill(p.Elem(), n, 0, &k)
	return p.Interface()
}

func fill(v reflect.Value, n, depth int, k *int) {
	*k++
	switch v.Kind() {
	case reflect.String:
		v.SetString(strings.Repeat("ab", 20))
	case reflect.Bool:
		v.SetBool(*k%2 == 0)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(int64(*k % 100))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(uint64(*k % 100))
	case reflect.Float32, reflect.Float64:
		v.SetFloat(float64(*k%100) / 8)
	case reflect.Interface:
		v.Set(reflect.ValueOf([]any{"text", int32(*k), types.Int64Text("7"), true}[*k%4]))
	case reflect.Pointer:
		if v.Type().Elem() != reflect.TypeFor[types.ErrorInfo]() || depth == 0 { // an error stands for the value
			v.Set(reflect.New(v.Type().Elem()))
			fill(v.Elem(), n, depth, k)
		}
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
		for _, key := range []string{"b", "a"} {
			x := reflect.New(v.Type().Elem()).Elem()
			fill(x, n, depth+1, k)
			v.SetMapIndex(reflect.ValueOf(key), x)
		}
	case reflect.Slice:
		items := n
		if depth > 0 {
			items = max(0, 3-depth)
		}
		v.Set(reflect.MakeSlice(v.Type(), items, items))
		for i := range items {
			fill(v.Index(i), n, depth+1, k)
		}
	case reflect.Struct:
		if at := v.FieldByName("At"); at.IsValid() && at.Kind() == reflect.Func { // a format.Items
			list := reflect.New(reflect.SliceOf(at.Type().Out(0))).Elem()
			fill(list, n, depth, k)
			v.FieldByName("Len").SetInt(int64(list.Len()))
			at.Set(reflect.MakeFunc(at.Type(), func(i []reflect.Value) []reflect.Value { return []reflect.Value{list.Index(int(i[0].Int()))} }))
			return
		}
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				fill(v.Field(i), n, depth, k)
			}
		}
	default:
		panic(fmt.Sprintf("a field of kind %v", v.Kind()))
	}
}

// partWriter counts octets, and looks how much more than before is in memory at the first write and
// each time that the output has doubled.
type partWriter struct {
	octets, writes, next int
	before, held         uint64
}

func (w *partWriter) Write(p []byte) (int, error) {
	if w.octets >= w.next {
		w.next = 2 * max(w.octets, 1)
		if now := liveHeap(); now > w.before {
			w.held = max(w.held, now-w.before)
		}
	}
	w.octets += len(p)
	w.writes++
	return len(p), nil
}

func liveHeap() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

func allocated(f func()) int {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return int(after.TotalAlloc - before.TotalAlloc)
}

// thrown is a format.TextWriter that keeps nothing.
type thrown struct{}

func (thrown) Write(p []byte) (int, error)       { return len(p), nil }
func (thrown) WriteString(s string) (int, error) { return len(s), nil }
func (thrown) WriteByte(byte) error              { return nil }

// Every result of a command is the JSON of encoding/json, and in each format it is written in
// parts: writing allocates a fraction of an octet for each octet of output beside the cells and
// lines that the result makes, and nothing of the output stays in memory.
func TestResultsAreWrittenInParts(t *testing.T) {
	large, n, want := 0, 0, 60
	if raceDetector {
		want = 15
	}
	for name, results := range resultTypes {
		for _, result := range results {
			n++
			small := filled(result, 3)
			var whole, got bytes.Buffer
			enc := json.NewEncoder(&whole)
			enc.SetIndent("", "  ")
			must(t, enc.Encode(small))
			if err := format.Write(&got, format.FormatJSON, small); err != nil || got.String() != whole.String() {
				t.Errorf("%s: %v\n%s\nwant\n%s", name, err, got.String(), whole.String())
			}
			for i, f := range []format.OutputFormat{format.FormatJSON, format.FormatText, format.FormatTable} {
				if raceDetector && i != n%3 {
					continue // one format for each result
				}
				if _, ok := result.(types.IOLeft); ok && f != format.FormatJSON {
					continue // a record of JSON alone
				}
				// The smallest of these with an output of several parts; none when no list of the result
				// is in this format.
				for n := 1000; n <= 4000; n *= 2 {
					if writtenInParts(t, name, f, filled(result, n)) {
						large++
						break
					}
				}
			}
		}
	}
	if large < want {
		t.Errorf("only %d large outputs", large)
	}
}

// writtenInParts checks the writing of result, when its output is large.
func writtenInParts(t *testing.T, name string, f format.OutputFormat, result any) bool {
	t.Helper()
	w := &partWriter{before: liveHeap()}
	must(t, format.Write(w, f, result))
	if w.octets < 1<<18 {
		return false
	}
	if w.held > 160<<10 || w.writes < w.octets>>17 {
		t.Errorf("%s %s: %d octets in %d writes, %d more in memory", name, f, w.octets, w.writes, w.held)
	}
	own := allocated(func() {
		switch f {
		case format.FormatJSON: // is made from the result itself
		case format.FormatText:
			result.(format.TextMarshaler).WriteText(thrown{})
		case format.FormatTable:
			table := result.(format.TableMarshaler)
			table.TableRows(func(...string) {})
			table.TableRows(func(...string) {})
		}
	})
	all := allocated(func() { must(t, format.Write(io.Discard, f, result)) })
	if per := float64(all-own) / float64(w.octets); per > 3 {
		t.Errorf("%s %s: %.1f octets allocated to write one of %d", name, f, per, w.octets)
	}
	runtime.KeepAlive(result)
	return true
}
