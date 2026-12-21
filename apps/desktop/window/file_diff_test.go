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
		{"create", "", "\t中文  \n\n", []diffRow{{diffAdded, 0, 1, "\t中文  "}, {diffAdded, 0, 2, ""}}},
		{"delete", "a\r\nb", "", []diffRow{{diffRemoved, 1, 0, "a"}, {diffRemoved, 2, 0, "b"}}},
		{"final newline", "a", "a\n", []diffRow{{diffRemoved, 1, 0, "a  [no newline]"}, {diffAdded, 0, 1, "a  [LF]"}}},
		{"line endings", "a\r\n", "a\n", []diffRow{{diffRemoved, 1, 0, "a  [CRLF]"}, {diffAdded, 0, 1, "a  [LF]"}}},
		{"insert then remove", "a\nb\nc\nd\n", "a\nx\nb\nd\n", []diffRow{
			{diffSame, 1, 1, "a"}, {diffAdded, 0, 2, "x"}, {diffSame, 2, 3, "b"},
			{diffRemoved, 3, 0, "c"}, {diffSame, 4, 4, "d"},
		}},
		{"replacement", "a\nb\nc", "x\nc", []diffRow{
			{diffRemoved, 1, 0, "a"}, {diffRemoved, 2, 0, "b"}, {diffAdded, 0, 1, "x"}, {diffSame, 3, 2, "c"},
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
		{diffSame, 1998, 1998, "h"}, {diffSame, 1999, 1999, "h"}, {diffSame, 2000, 2000, "h"},
		{diffAdded, 0, 2001, "new"},
		{diffSame, 2001, 2002, "1"}, {diffSame, 2002, 2003, "2"}, {diffSame, 2003, 2004, "3"},
		{kind: diffGap},
		{diffSame, 2005, 2006, "5"}, {diffSame, 2006, 2007, "6"}, {diffSame, 2007, 2008, "7"},
		{diffRemoved, 2008, 0, "old"},
		{diffSame, 2009, 2009, "t"}, {diffSame, 2010, 2010, "t"}, {diffSame, 2011, 2011, "t"},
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
