package timeline

import (
	"slices"
	"strconv"
)

// add appends item to the conversation under an ID made from base.
func (s *State) add(item *Item, base string) *Item {
	return s.insertBefore(item, base, nil)
}

// insertBefore puts item right before next in the conversation, or at the end
// when next is not in it.
func (s *State) insertBefore(item *Item, base string, next *Item) *Item {
	item.ID = s.newID(base)
	s.items = insertItem(s.items, item, next)
	s.past.items = insertItem(s.past.items, item, next)
	s.past.made[item] = s.head
	return item
}

// remove takes item out of the conversation, as if it had never been made.
func (s *State) remove(item *Item) {
	is := func(it *Item) bool { return it == item }
	s.items = slices.DeleteFunc(slices.Clone(s.items), is)
	s.past.items = slices.DeleteFunc(slices.Clone(s.past.items), is)
	delete(s.past.made, item)
}

// insertItem puts item right before next in items, or at their end.
func insertItem(items []*Item, item, next *Item) []*Item {
	i := -1
	if next != nil {
		i = slices.Index(items, next)
	}
	if i < 0 {
		return append(items, item)
	}
	return slices.Insert(items, i, item)
}

// newID returns base, or base with a counter when base is taken, so IDs stay
// unique and come out the same on every replay.
func (s *State) newID(base string) string {
	id := base
	for n := 2; s.ids[id]; n++ {
		id = base + "#" + strconv.Itoa(n)
	}
	s.ids[id] = true
	return id
}

// keyOf returns id, or the Event's number when id is empty.
func keyOf(id string, number uint64) string {
	if id != "" {
		return id
	}
	return "n" + strconv.FormatUint(number, 10)
}
