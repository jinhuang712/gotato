package window

import "github.com/jinhuang712/gotato/harness/contract"

// itemKind is what one line of the sidebar's list is.
type itemKind int

const (
	// itemRow is a conversation.
	itemRow itemKind = iota
	// itemFolder heads the conversations of one folder, and folds them.
	itemFolder
	// itemWorkspace heads the conversations of one named Workspace, and
	// folds them.
	itemWorkspace
	// itemDay heads the conversations of one day or more, and folds them.
	itemDay
	// itemPinned heads the conversations the person pinned, and folds them.
	itemPinned
	// itemMore is the line that says how many conversations the filter hides.
	itemMore
)

// sideItem is one line of the sidebar's list: a conversation, the header of
// a group, or the line of the hidden ones. A conversation is named by its ID
// alone, and its card says what it shows: the line then stays the same while its
// Session changes, and the list keeps the card.
type sideItem struct {
	// placeName is the words of a header: of a folder, a Workspace, a day or Pinned.
	placeName

	kind itemKind
	key  string
	// session is the ID of the conversation of an itemRow.
	session string
	// sub is the name of its folder or Workspace, for a row that does not stand
	// under the header of it, and pinned says the row stands under Pinned.
	sub    string
	pinned bool
	// path is the folder of an itemFolder.
	path string
	// space is the ID of the named Workspace an itemWorkspace heads.
	space string
	groupFold

	// day is the group of an itemDay.
	day dayGroup
	// count is the number of the hidden for an itemMore.
	count int
	// grouped says the conversation stands in the group of the folder path.
	grouped bool
	// aloft says the line is drawn on the pointer, with its group.
	aloft bool
	// afterWorkspaces marks the first plain group below the named Workspaces.
	afterWorkspaces bool
	// first says that a header is the list's first line, which has less room
	// over it.
	first bool
}

// groupFold is how the group of a header stands: whether it is folded, and the
// states of its conversations counted, which its one line then says.
type groupFold struct {
	folded bool
	tally  stateTally
}

// heads says the line is the header of a group.
func (it sideItem) heads() bool { return it.kind != itemRow && it.kind != itemMore }

// headsFolder says the line heads the group of a folder, a named Workspace's or
// a plain one.
func (it sideItem) headsFolder() bool { return it.kind == itemFolder || it.kind == itemWorkspace }

// headTop is the room over a header.
func (it sideItem) headTop() float32 {
	if it.first {
		return headTopFirst
	}
	return headTopUsual
}

// titleOf is the title a conversation shows.
func titleOf(s contract.SessionInfo) string {
	if s.Title != "" {
		return s.Title
	}
	return "New conversation"
}

const conversationsGroup = "Conversations"

// placeRow names a conversation's group when its header isn't there to do so.
func (l listing) placeRow(s contract.SessionInfo) sideItem {
	name := conversationsGroup
	if s.Workspace != "" {
		name = l.places.name(s.Workspace)
	}
	return sideItem{kind: itemRow, key: s.ID, session: s.ID, sub: name}
}

// twoLines makes a row of each Session that names its folder under its
// title, as the lists with no folder groups do.
func (l listing) twoLines(list []contract.SessionInfo) []sideItem {
	items := make([]sideItem, 0, len(list))
	for _, s := range list {
		items = append(items, l.placeRow(s))
	}
	return items
}
