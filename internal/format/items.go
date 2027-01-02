// SPDX-License-Identifier: MIT

package format

import (
	"encoding/json"
	"iter"
)

// Items is a long list of a result of which each item is made when it is written, and let go
// after it: the result keeps what the items are made of, and not all of them a second time. It
// is written more than once (the widths of a table, the check of a JSON document), so At gives
// the same item for an index each time.
type Items[T any] struct {
	Len int
	At  func(i int) T
}

// ItemsOf is a list that is there.
func ItemsOf[T any](list []T) Items[T] {
	return Items[T]{Len: len(list), At: func(i int) T { return list[i] }}
}

// All gives each item with its index.
func (s Items[T]) All() iter.Seq2[int, T] {
	return func(yield func(int, T) bool) {
		for i := range s.Len {
			if !yield(i, s.At(i)) {
				return
			}
		}
	}
}

// MarshalJSON is the list as an array, [] without an item. [WriteJSON] does not call it: it
// writes item by item.
func (s Items[T]) MarshalJSON() ([]byte, error) {
	list := make([]T, 0, s.Len)
	for _, x := range s.All() {
		list = append(list, x)
	}
	return json.Marshal(list)
}

// itemLister is every Items. each calls f with a pointer to each item, which is the next one
// after f returns.
type itemLister interface {
	each(f func(item any) error) error
}

func (s Items[T]) each(f func(item any) error) error {
	item := new(T)
	for i := range s.Len {
		*item = s.At(i)
		if err := f(item); err != nil {
			return err
		}
	}
	return nil
}
