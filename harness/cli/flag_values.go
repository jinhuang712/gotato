package cli

import (
	"errors"
	"slices"
	"strings"
)

// choice is a flag that takes one word of a list.
type choice[T ~string] struct {
	value   *T
	choices []T
}

// String implements flag.Value.
func (c choice[T]) String() string {
	if c.value == nil {
		return ""
	}
	return string(*c.value)
}

// Get implements flag.Getter.
func (c choice[T]) Get() any { return c.String() }

// Set implements flag.Value.
func (c choice[T]) Set(word string) error {
	if !slices.Contains(c.choices, T(word)) {
		return errors.New("choose one of " + strings.Join(c.names(), ", "))
	}
	*c.value = T(word)
	return nil
}

func (c choice[T]) names() []string {
	names := make([]string, len(c.choices))
	for i, word := range c.choices {
		names[i] = string(word)
	}
	return names
}

// repeated is a flag that each use adds a value to.
type repeated struct {
	values *[]string
	// blankClears says that an empty value takes away those before it.
	blankClears bool
}

// String implements flag.Value.
func (r repeated) String() string {
	if r.values == nil {
		return ""
	}
	return strings.Join(*r.values, " ")
}

// Set implements flag.Value.
func (r repeated) Set(value string) error {
	if value == "" && r.blankClears {
		*r.values = nil
		return nil
	}
	*r.values = append(*r.values, value)
	return nil
}
