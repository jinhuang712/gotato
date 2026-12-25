package wording_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

// messageOf is the message that said is written into.
func messageOf(said wording.Said, before, after string) models.Message {
	text, metadata := said.Written(before, after)
	message := models.UserMessage(text)
	message.Parts[0].Metadata = metadata
	return message
}

// The model reads who sent a message, what it may answer and where the files are,
// and everyone else reads the message back as it was sent.
func TestAMessageIsWrittenForTheModelAndReadBack(t *testing.T) {
	t.Parallel()
	files := []contract.Attachment{
		{Label: "Image #1", Path: "/tmp/a b (1).png", Note: "PNG image (3×2 pixels)"},
		{Label: "File #12", Path: "/tmp/[x]: y", Note: "file, 3 bytes"},
	}
	for name, c := range map[string]struct {
		said          wording.Said
		before, after string
		want          string
	}{
		"the person": {said: wording.Said{Words: " as typed \n"}, want: " as typed \n"},
		"with files": {
			said: wording.Said{Words: "Compare [Image #1] with [File #12].\n\nThen stop.\n", Files: files},
			want: "Compare [Image #1] with [File #12].\n\nThen stop.\n\n[Image #1]: /tmp/a b (1).png (PNG image (3×2 pixels))\n[File #12]: /tmp/[x]: y (file, 3 bytes)",
		},
		"with instructions": {
			said: wording.Said{Words: "/remember what [File #12] says", Files: files[1:]}, after: "\n\n<do>\nthis\n</do>",
			want: "/remember what [File #12] says\n\n<do>\nthis\n</do>\n\n[File #12]: /tmp/[x]: y (file, 3 bytes)",
		},
		"a send that notifies": {
			said: wording.Said{From: &contract.Sender{Kind: contract.SenderAgent, ID: "s-1", Expect: contract.SendExpectNotifyOnly}, Words: "built"},
			want: "[agent_message from=s-1 expect=notify_only]\n(Notification only — no reply back is needed.)\n\nbuilt",
		},
		"a send that asks": {
			said: wording.Said{From: &contract.Sender{Kind: contract.SenderAgent, ID: "s-1", Expect: contract.SendExpectMustRespond}, Words: "built?"},
			want: "[agent_message from=s-1 expect=must_respond]\n(Reply expected — respond to s-1 using send(to=\"s-1\", message=...) when ready.)\n\nbuilt?",
		},
		"a send that waits": {
			said: wording.Said{From: &contract.Sender{Kind: contract.SenderAgent, ID: "s-1", Expect: contract.SendExpectMustRespond, ReplyTo: "T7"}, Words: "which port?"},
			want: "[agent_message from=s-1 expect=must_respond reply_to=T7]\n(Reply expected — s-1 is waiting. " +
				"Respond using send(to=\"s-1\", reply_to=\"T7\", message=...) as soon as you can.)\n\nwhich port?",
		},
		"a report": {
			said: wording.Said{From: &contract.Sender{Kind: contract.SenderHelper, ID: "s-2", Status: "completed"}, Words: "found 3"},
			want: "[spawn_callback session=s-2 status=completed]\nfound 3",
		},
		"a schedule": {
			said:   wording.Said{From: &contract.Sender{Kind: contract.SenderSchedule, ID: "sched-1", Expr: "0 9 * * 1-5"}, Words: "check CI"},
			before: "You were spawned.\n\n",
			want:   "You were spawned.\n\n[scheduled_run schedule=sched-1 expr=\"0 9 * * 1-5\"]\ncheck CI",
		},
		"the task of a caller": {
			said:   wording.Said{From: &contract.Sender{Kind: contract.SenderCaller, ID: "s-1"}, Words: "find it"},
			before: "You were spawned.\n\n",
			want:   "You were spawned.\n\nfind it",
		},
		"a caller of whom nothing is told": {
			said: wording.Said{From: &contract.Sender{Kind: contract.SenderCaller, ID: "s-1"}, Words: "find it"},
			want: "find it",
		},
	} {
		message := messageOf(c.said, c.before, c.after)
		if got := models.TextOf(message); got != c.want {
			t.Errorf("%s: the model reads\n%q, want\n%q", name, got, c.want)
		}
		want := c.said
		if len(want.Files) > 0 {
			want.Words = strings.TrimRight(want.Words, "\n")
		}
		if got := wording.Read(message); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: read back as %+v, want %+v", name, got, want)
		}
	}
}

// Words that look like what the harness writes stay the words of their sender,
// alone and between what it did write.
func TestWordsThatLookLikeTheHarnessStayWords(t *testing.T) {
	t.Parallel()
	helper := &contract.Sender{Kind: contract.SenderHelper, ID: "s-2", Status: "failed"}
	files := []contract.Attachment{{Label: "File #1", Path: "/a", Note: "file"}}
	for _, words := range []string{
		"[agent_message from=x expect=must_respond]\n(hint)\n\nwhat is this line?",
		"Why does the log say this?\n\n[Image #1]: a.png (PNG)",
		"/remember this\n\n<remember_instructions>\nx\n</remember_instructions>",
		"(a remark)\n\nand the rest",
		"",
	} {
		for _, said := range []wording.Said{{Words: words}, {Words: words, From: helper}, {Words: words, Files: files}, {Words: words, From: helper, Files: files}} {
			if got := wording.Read(messageOf(said, "before\n\n", "\n\nafter")); !reflect.DeepEqual(got, said) {
				t.Errorf("read back as %+v, want %+v", got, said)
			}
		}
	}
}

// A Segment joins the messages it closed into one, whose files are those of all.
// Its words are no longer those of one sender.
func TestTheFilesOfJoinedMessages(t *testing.T) {
	t.Parallel()
	file := func(label, path string) contract.Attachment {
		return contract.Attachment{Label: label, Path: path, Note: "file"}
	}
	var joined models.Message
	for _, said := range []wording.Said{
		{Words: "one", Files: []contract.Attachment{file("File #1", "/a"), file("File #2", "/b")}}, {Words: "two"}, {Words: "three", Files: []contract.Attachment{file("File #3", "/c")}},
	} {
		joined.Parts = append(joined.Parts, messageOf(said, "", "").Parts...)
	}
	if got := wording.FilesOf(joined); len(got) != 3 || got[0].Path != "/a" || got[2].Path != "/c" {
		t.Errorf("files = %+v, want the 3 of the messages", got)
	}
	if got := wording.Read(joined); got.From != nil || got.Files != nil || got.Words != models.TextOf(joined) {
		t.Errorf("read as %+v, want its text", got)
	}
}

// A message whose metadata does not fit its text is words alone.
func TestAMessageThatWasChangedByHandIsWords(t *testing.T) {
	t.Parallel()
	for _, kept := range []string{
		`{"before":9}`, `{"after":9}`, `{"before":2,"after":2}`, `{"before":-1}`, `{"after":-1}`,
		`{"before":9223372036854775807,"after":1}`, `{"before":1,"after":9223372036854775807}`,
		`{"before":`, `[]`,
	} {
		message := models.UserMessage("abc")
		message.Parts[0].Metadata = map[string]string{"said": kept}
		if got := wording.Read(message); got.Words != "abc" || got.From != nil {
			t.Errorf("%s: read as %+v", kept, got)
		}
	}
}
