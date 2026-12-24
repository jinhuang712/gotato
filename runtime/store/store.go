package store

import "github.com/jinhuang712/gotato/runtime/record"

// InstanceRow is one Instance's Liveness row.
type InstanceRow struct {
	ID       string `json:"id"`
	Draining bool   `json:"draining,omitempty"`
	// Address is where a caller can reach this Instance's own endpoint, if its
	// operator set one. Gotato only carries it: a message that reaches another
	// Instance is answered with the writer's Address (not_writer).
	Address string `json:"address,omitempty"`
}

// InstanceState is what a store knows of an Instance: whether its Liveness
// row is alive by the store's clock, whether it is draining, and the Address
// it advertises.
type InstanceState struct {
	ID       string `json:"id"`
	Alive    bool   `json:"alive"`
	Draining bool   `json:"draining,omitempty"`
	Address  string `json:"address,omitempty"`
}

// Store is the two Extensions of a Session's storage: the Records it keeps, and
// the Liveness rows of the Instances that run them. Each is an interface of its
// own, so a service may keep them in two databases. Gotato calls what each
// declares and finds an optional capability by type assertion on the field,
// as it finds Lister in Records, so a type that wraps one must pass on the
// capabilities of what it wraps. A Store has no methods and gains none.
type Store struct {
	Records  Records
	Liveness Liveness
}

// ListQuery asks a Lister for one page of Records.
type ListQuery struct {
	// Limit is the most Infos the page holds. 0 or less leaves the size
	// to the store; a store may also return fewer than Limit.
	Limit int
	// Cursor is the Next of the page before, or empty for the first page.
	Cursor string
}

// ListPage is one page of Records, the most recently updated first.
type ListPage struct {
	Infos []record.Info `json:"sessions"`
	// Next is the Cursor of the page that follows, or empty after the last
	// page, which a page without Infos always is. A Record updated while a
	// caller pages may repeat or be skipped.
	Next string `json:"next,omitempty"`
}
