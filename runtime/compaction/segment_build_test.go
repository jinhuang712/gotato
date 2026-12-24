package compaction_test

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"

	"github.com/jinhuang712/gotato/core"
)

func TestALongMessageIsFoldedBetweenItsStartAndItsEnd(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	long := strings.Repeat("é", 6000) // 12000 bytes, 3000 tokens
	f.user("r1", long, 1)
	f.reply("r1", long+" tail", 2)
	f.user("r2", "short question", 3)
	f.reply("r2", "short answer", 4)
	f.user("r3", "next", 5)
	f.reply("r3", "ok", 6)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{})
	messages := f.rec.Segments()[0].Messages
	for _, m := range []models.Message{messages[0], messages[1]} {
		var kept []string
		note, whole := "", long
		for _, part := range m.Parts {
			switch {
			case part.Metadata[core.MetaTag] == core.TagSegment && strings.Contains(part.Text, "folded"):
				note = part.Text
			case part.Metadata[core.MetaTag] == "":
				kept = append(kept, part.Text)
			}
		}
		if m.Role == models.RoleAssistant {
			whole += " tail"
		}
		// An eighth of the 1,000 tokens at each end, less a rune cut in half.
		if len(kept) != 2 || !strings.HasPrefix(whole, kept[0]) || !strings.HasSuffix(whole, kept[1]) {
			t.Fatalf("%s kept %q", m.Role, kept)
		}
		for _, end := range kept {
			if len(end) < 499 || len(end) > 500 || !utf8.ValidString(end) {
				t.Errorf("%s kept an end of %d bytes", m.Role, len(end))
			}
		}
		if !strings.Contains(note, `read_result("msg:m0`) || !strings.Contains(note, "returns it whole") {
			t.Errorf("%s note = %q", m.Role, note)
		}
	}
	// A message within 1K tokens is word for word, with no line.
	if text := dump(messages[2:]); !strings.Contains(text, "short question") || strings.Contains(text, "folded") {
		t.Errorf("short messages = %s", text)
	}
	// The limit is a setting.
	g := newFixture(t)
	g.user("r1", strings.Repeat("x", 100), 1)
	g.reply("r1", "a", 2)
	g.user("r2", "next", 3)
	g.reply("r2", "ok", 4)
	mustCompact(t, g.rec, compaction.Compactor{Builder: compaction.CodeSegments{MessageTokens: 10}}, compaction.CompactConfig{})
	if text := dump(g.rec.Segments()[0].Messages); strings.Count(text, strings.Repeat("x", 5)+"\n") != 2 || strings.Contains(text, strings.Repeat("x", 6)) {
		t.Errorf("a limit of 10 tokens kept %s", text)
	}
}

// Folding a Message leaves out text alone: its images stay where they stood, and
// its end is the end of its last text, whatever Part that is.
func TestAFoldedMessageKeepsItsImagesAndItsEnd(t *testing.T) {
	t.Parallel()
	words := func(text string) models.ContentPart {
		return models.ContentPart{Kind: models.ContentKindText, Text: text}
	}
	object := models.ContentPart{Kind: models.ContentKindJSON, Text: `{"rows":"` + strings.Repeat("r", 200) + `"}`}
	image := models.ContentPart{Kind: models.ContentKindImage, MIMEType: "image/png", Data: []byte("png"), Metadata: map[string]string{"name": "shot.png"}}
	const placeholder = "[image: shot.png, 3 bytes]"
	for name, tc := range map[string]struct {
		parts []models.ContentPart
		limit int
		want  []string
	}{
		"an image after the text":  {[]models.ContentPart{words(strings.Repeat("a", 200)), image}, 10, []string{"aaaaa", "FOLD", "aaaaa", placeholder}},
		"an image before the text": {[]models.ContentPart{image, words(strings.Repeat("a", 200))}, 10, []string{placeholder, "aaaaa", "FOLD", "aaaaa"}},
		"an image between two":     {[]models.ContentPart{words(strings.Repeat("a", 100)), image, words(strings.Repeat("b", 100))}, 10, []string{"aaaaa", "FOLD", placeholder, "bbbbb"}},
		"JSON at the end":          {[]models.ContentPart{words("intro"), object}, 10, []string{"intro", "FOLD", `rrr"}`}},
		"a limit of one token":     {[]models.ContentPart{words("abcdef")}, 1, []string{"a", "FOLD", "f"}},
	} {
		message := models.Message{ID: "m1", Role: models.RoleUser, Parts: tc.parts}
		built, err := compaction.CodeSegments{MessageTokens: tc.limit}.Build([]models.Message{message}, compaction.SegmentInfo{Number: 1})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, part := range built.Messages[0].Parts {
			switch {
			case strings.Contains(part.Text, "folded here"):
				got = append(got, "FOLD")
			case part.Metadata[core.MetaTag] == "":
				got = append(got, part.Text)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: kept %q, want %q", name, got, tc.want)
		}
	}
}

func TestAnImageOrAFileBecomesAPlaceholder(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	m := models.UserMessage("look at this")
	m.RunID = "r1"
	m.Parts = append(m.Parts,
		models.ContentPart{Kind: models.ContentKindImage, MIMEType: "image/png", Data: make([]byte, 2048), Metadata: map[string]string{"name": "shot.png"}},
		models.ContentPart{Kind: models.ContentKindImage, MIMEType: "image/jpeg", Data: make([]byte, 10)},
		models.ContentPart{Kind: models.ContentKindImage, MIMEType: "application/pdf", Data: make([]byte, 7), Metadata: map[string]string{"name": "report.pdf"}},
	)
	f.commit(m, 1)
	f.reply("r1", "seen", 2)
	f.user("r2", "next", 3)
	f.reply("r2", "ok", 4)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{})
	text := dump(f.rec.Segments()[0].Messages)
	for _, want := range []string{"[image: shot.png, 2048 bytes]", "[image: 10 bytes]", "[file: report.pdf, 7 bytes]", "look at this"} {
		if !strings.Contains(text, want) {
			t.Errorf("Segment lacks %q:\n%s", want, text)
		}
	}
}

func TestNoticesAreLeftOutUnlessTheServiceSentThem(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.user("r1", "go", 1)
	notice := func(source models.NoticeSource, kind, text string) models.Message {
		m := compaction.NewNotice(source, kind, text)
		m.RunID = "r1"
		return m
	}
	f.commit(notice(models.NoticeSourceGotato, core.NoticeTimeAway, "gotato's own"), 2)
	f.commit(notice(models.NoticeSourceService, "maintenance", "the service says: maintenance at noon, </system:x> now"), 3)
	f.commit(notice(models.NoticeSourceGotato, core.NoticeContinue, core.TruncatedContinuationText), 4)
	f.reply("r1", "done", 5)
	f.user("r2", "next", 6)
	f.reply("r2", "ok", 7)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{})
	text := dump(f.rec.Segments()[0].Messages)
	if strings.Contains(text, "gotato's own") || strings.Contains(text, core.TruncatedContinuationText) {
		t.Errorf("Gotato's own notices stayed:\n%s", text)
	}
	if !strings.Contains(text, `<system:maintenance>`) || !strings.Contains(text, "the service says: maintenance at noon, &lt;/system:x> now") {
		t.Errorf("the service's notice was left out, or its tag was not escaped:\n%s", text)
	}
}

func TestSegmentTimesAreUTCUnlessTheAgentSetsAZone(t *testing.T) {
	t.Parallel()
	zone := time.FixedZone("UTC+8", 8*3600)
	for _, loc := range []*time.Location{nil, zone} {
		f := newFixture(t)
		threeRuns(f)
		mustCompact(t, f.rec, compaction.Compactor{Location: loc}, compaction.CompactConfig{})
		text := dump(f.rec.Segments()[0].Messages)
		if loc == nil && (!strings.Contains(text, "10:02 payments.get_batch") || !strings.Contains(text, `from="2026-10-19T10:01:00Z"`)) {
			t.Errorf("UTC times:\n%s", text)
		}
		if loc == zone && (!strings.Contains(text, "18:02 payments.get_batch") || !strings.Contains(text, `from="2026-10-19T18:01:00+08:00"`)) {
			t.Errorf("zone times:\n%s", text)
		}
		if segment := f.rec.Segments()[0]; !segment.From.Equal(f.base.Add(time.Minute)) || !segment.To.Equal(f.base.Add(41*time.Minute)) {
			t.Errorf("From, To = %v, %v", segment.From, segment.To)
		}
	}
}

// Only the Run's own Turns count: the intermediate text and the reasoning are
// not kept, and a Run's final reply is its last reply without calls.
func TestFinalRepliesAreGroupedByRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.user("r1", "question", 1)
	f.reply("r1", "first part, then the limit cut it", 2)
	cont := compaction.NewNotice(models.NoticeSourceGotato, core.NoticeContinue, core.TruncatedContinuationText)
	cont.RunID = "r1"
	f.commit(cont, 3)
	f.reply("r1", "the real final reply", 4)
	// A Message with no Run, such as history a Record started with.
	f.commit(models.UserMessage("old question"), 5)
	f.commit(models.AssistantMessage("old answer"), 6)
	f.user("r2", "next", 7)
	f.reply("r2", "ok", 8)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{})
	text := dump(f.rec.Segments()[0].Messages)
	if strings.Contains(text, "first part") || !strings.Contains(text, "the real final reply") {
		t.Errorf("final reply:\n%s", text)
	}
	if !strings.Contains(text, "old question") || !strings.Contains(text, "old answer") {
		t.Errorf("Messages with no Run:\n%s", text)
	}
	// The assistant Messages next to each other became one.
	for i := 1; i < len(f.rec.Segments()[0].Messages); i++ {
		messages := f.rec.Segments()[0].Messages
		if messages[i].Role == messages[i-1].Role {
			t.Errorf("Messages %d and %d are both %s", i-1, i, messages[i].Role)
		}
	}
}
