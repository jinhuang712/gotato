package store

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// defaultListLimit is the page MemoryStore and FileStore return when the
// query names no Limit.
const defaultListLimit = 100

// listCursor is a place in a listing, which is what the reference stores' Cursor
// holds: that of the last Info of the page before.
type listCursor struct {
	At time.Time `json:"at"`
	ID string    `json:"id"`
}

func placeOf(info record.Info) listCursor { return listCursor{At: info.UpdatedAt, ID: info.ID} }

// compareNewestFirst orders the places of a listing: the last updated first, and
// by ID those of one time. The listing is sorted by it and a Cursor found by it,
// so no page repeats or skips an Info that did not change.
func compareNewestFirst(a, b listCursor) int {
	return cmp.Or(b.At.Compare(a.At), strings.Compare(a.ID, b.ID))
}

// pageOf sorts infos, the most recently updated first, and returns the page
// q asks for. A Cursor that was not made by pageOf is invalid_argument.
func pageOf(infos []record.Info, q ListQuery) (ListPage, error) {
	slices.SortFunc(infos, func(a, b record.Info) int { return compareNewestFirst(placeOf(a), placeOf(b)) })
	if q.Cursor != "" {
		var err error
		if infos, err = afterCursor(infos, q.Cursor); err != nil {
			return ListPage{}, err
		}
	}
	limit := q.Limit
	if limit <= 0 {
		limit = defaultListLimit
	}
	page := ListPage{Infos: infos}
	if len(infos) > limit {
		page.Infos = infos[:limit]
		next, err := nextCursor(page.Infos[limit-1])
		if err != nil {
			return ListPage{}, err
		}
		page.Next = next
	}
	return page, nil
}

// afterCursor returns the Infos of the sorted infos that follow the position
// cursor names. A cursor that pageOf did not make is invalid_argument.
func afterCursor(infos []record.Info, cursor string) ([]record.Info, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	var after listCursor
	if err == nil {
		err = json.Unmarshal(raw, &after)
	}
	if err != nil {
		return nil, models.ErrorOf(models.CodeInvalidArgument, "store: the list cursor is not one this store made")
	}
	i, found := slices.BinarySearchFunc(infos, after, func(info record.Info, at listCursor) int {
		return compareNewestFirst(placeOf(info), at)
	})
	if found {
		i++
	}
	return infos[i:], nil
}

// nextCursor returns the Cursor of the page that follows the one ending at last.
func nextCursor(last record.Info) (string, error) {
	raw, err := json.Marshal(placeOf(last))
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}
