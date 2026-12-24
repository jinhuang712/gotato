package store

import "github.com/jinhuang712/gotato/models"

var (
	// ErrInvalidID is returned by a Store for a Session ID or an Instance ID it
	// cannot keep: see CheckID. It carries models.CodeInvalidArgument. Every
	// store refuses the IDs CheckID does, and may refuse more.
	ErrInvalidID = models.ErrorOf(models.CodeInvalidArgument, "the ID is not one a store can keep")

	// ErrExists is returned by Records.Create for an ID the store already holds.
	ErrExists = models.ErrorOf(models.CodeInvalidState, "the store holds a Record of that ID already")

	// ErrConflict is returned by Records.Append when the position after its head is
	// already taken, or the head is not where the writer read it: another writer
	// wrote first. It carries models.CodeConflict.
	ErrConflict = models.ErrorOf(models.CodeConflict, "another writer wrote to this Record first")

	// ErrExpired is returned by Liveness.Beat for a Liveness row that has expired.
	// An expired row never comes back to life: its Instance must start again
	// with a new identity.
	ErrExpired = models.ErrorOf(models.CodeInvalidState, "the liveness row has expired")
)
