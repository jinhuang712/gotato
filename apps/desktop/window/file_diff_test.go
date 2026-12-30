package window

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestLineDiff(t *testing.T) {
	for _, tc := range []struct {
		name, before, after string
		want                []diffRow
	}{
		{"empty", "", "", nil},
		{"identical", "same\n", "same\n", nil},
		{"create", "", "\t中文  \n\n", []diffRow{{diffAdded, 0, 1, "\t中文  ", 0, 0}, {diffAdded, 0, 2, "", 0, 0}}},
		{"delete", "a\r\nb", "", []diffRow{{diffRemoved, 1, 0, "a", 0, 0}, {diffRemoved, 2, 0, "b", 0, 0}}},
		{"final newline", "a", "a\n", []diffRow{{diffRemoved, 1, 0, "a  [no newline]", 0, 0}, {diffAdded, 0, 1, "a  [LF]", 0, 0}}},
		{"line endings", "a\r\n", "a\n", []diffRow{{diffRemoved, 1, 0, "a  [CRLF]", 0, 0}, {diffAdded, 0, 1, "a  [LF]", 0, 0}}},
		{"insert then remove", "a\nb\nc\nd\n", "a\nx\nb\nd\n", []diffRow{
			{diffSame, 1, 1, "a", 0, 0}, {diffAdded, 0, 2, "x", 0, 0}, {diffSame, 2, 3, "b", 0, 0},
			{diffRemoved, 3, 0, "c", 0, 0}, {diffSame, 4, 4, "d", 0, 0},
		}},
		{"replacement", "a\nb\nc", "x\nc", []diffRow{
			{diffRemoved, 1, 0, "a", 0, 0}, {diffRemoved, 2, 0, "b", 0, 0}, {diffAdded, 0, 1, "x", 0, 0}, {diffSame, 3, 2, "c", 0, 0},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := lineDiff(tc.before, tc.after)
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("lineDiff = %+v, %v, want %+v", got, err, tc.want)
			}
		})
	}
}

func TestLineDiffContext(t *testing.T) {
	head := strings.Repeat("h\n", 2000)
	tail := strings.Repeat("t\n", 2000)
	middle := "1\n2\n3\n4\n5\n6\n7\n"
	rows, err := lineDiff(head+middle+"old\n"+tail, head+"new\n"+middle+tail)
	want := []diffRow{
		{diffSame, 1998, 1998, "h", 0, 0}, {diffSame, 1999, 1999, "h", 0, 0}, {diffSame, 2000, 2000, "h", 0, 0},
		{diffAdded, 0, 2001, "new", 0, 0},
		{diffSame, 2001, 2002, "1", 0, 0}, {diffSame, 2002, 2003, "2", 0, 0}, {diffSame, 2003, 2004, "3", 0, 0},
		{kind: diffGap},
		{diffSame, 2005, 2006, "5", 0, 0}, {diffSame, 2006, 2007, "6", 0, 0}, {diffSame, 2007, 2008, "7", 0, 0},
		{diffRemoved, 2008, 0, "old", 0, 0},
		{diffSame, 2009, 2009, "t", 0, 0}, {diffSame, 2010, 2010, "t", 0, 0}, {diffSame, 2011, 2011, "t", 0, 0},
	}
	if err != nil || !slices.Equal(rows, want) {
		t.Fatalf("lineDiff = %+v, %v, want %+v", rows, err, want)
	}
}

func TestLineDiffLimits(t *testing.T) {
	for _, tc := range []struct {
		name, before, after string
		want                error
	}{
		{"nul", "a\x00", "", errDiffBinary},
		{"invalid utf8", "", "\xff", errDiffBinary},
		{"bytes", strings.Repeat("x", diffMaxBytes+1), "", errDiffLarge},
		{"lines", "", strings.Repeat("\n", diffMaxLines+1), errDiffLarge},
		{"table", strings.Repeat("x\n", 1024), strings.Repeat("y\n", 1024), errDiffLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if rows, err := lineDiff(tc.before, tc.after); !errors.Is(err, tc.want) || len(rows) != 0 {
				t.Fatalf("lineDiff returned %d rows and %v, want %v", len(rows), err, tc.want)
			}
		})
	}
}
