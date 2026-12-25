package postoffice

import (
	"maps"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

func letterMessage(letter Letter) models.Message {
	return models.Message{Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: letter.Kind}, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: letter.Text}}}
}

// Each letter brings the model from what the conversation told it to what is on
// offer, and the conversation alone says what it was told.
func TestToolsOfferedAppendsOnlyWhatDiffers(t *testing.T) {
	t.Parallel()
	find := Offer{Name: "crm.find", Line: `{"name":"crm.find","description":"Find a customer"}`}
	changed := Offer{Name: "crm.find", Line: `{"name":"crm.find","description":"Find a person"}`}
	erp := GroupOffer("erp", "has 214 tools: pick \"erp\" lists them")
	search := Offer{Name: "web_search", Line: `{"name":"web_search"}`}
	var history []models.Message
	steps := []struct {
		name  string
		scope OfferScope
		now   []Offer
		has   []string
		lacks []string
		sent  bool
	}{
		{"own tools first", InternalOffers, []Offer{search}, []string{internalToolsText, search.Line}, nil, true},
		{"nothing differs", InternalOffers, []Offer{search}, nil, nil, false},
		{"no server", ExternalOffers, nil, nil, nil, false},
		{"a server", ExternalOffers, []Offer{find, erp}, []string{externalToolsText, find.Line, erp.Line}, []string{"web_search"}, true},
		{"a changed definition", ExternalOffers, []Offer{changed, erp}, []string{changedToolsText, changed.Line}, []string{"erp", find.Line}, true},
		{"a server that is gone", ExternalOffers, []Offer{erp}, []string{goneToolsText + "crm.find"}, []string{changedToolsText}, true},
		{"a group that is gone", ExternalOffers, nil, []string{goneToolsText + "erp.*"}, nil, true},
		{"nothing is left to say", ExternalOffers, nil, nil, nil, false},
	}
	for _, step := range steps {
		letter, sent := ToolsOffered("s", step.scope, ToldOffers(history), step.now)
		if sent != step.sent {
			t.Fatalf("%s: sent = %v, want %v: %s", step.name, sent, step.sent, letter.Text)
		}
		for _, want := range step.has {
			if !strings.Contains(letter.Text, want) {
				t.Errorf("%s lacks %q:\n%s", step.name, want, letter.Text)
			}
		}
		for _, not := range step.lacks {
			if strings.Contains(letter.Text, not) {
				t.Errorf("%s holds %q:\n%s", step.name, not, letter.Text)
			}
		}
		if sent {
			history = append(history, letterMessage(letter))
		}
	}
	if told := ToldOffers(history); !maps.Equal(told, map[string]string{"web_search": search.Line}) {
		t.Errorf("at the end the model knows %v", told)
	}
}

// A server may put a comma in a name. The conversation then tells of the tool
// that went once, not at every Turn.
func TestAToolWhoseNameHoldsACommaGoesOnce(t *testing.T) {
	t.Parallel()
	odd := Offer{Name: "crm.find, all", Line: `{"name":"crm.find, all"}`}
	find := Offer{Name: "crm.find", Line: `{"name":"crm.find"}`}
	last := Offer{Name: "crm.last", Line: `{"name":"crm.last"}`}
	var history []models.Message
	for _, now := range [][]Offer{{odd, find, last}, {last}} {
		letter, sent := ToolsOffered("s", ExternalOffers, ToldOffers(history), now)
		if !sent {
			t.Fatalf("no letter tells of %v", now)
		}
		history = append(history, letterMessage(letter))
	}
	if letter, sent := ToolsOffered("s", ExternalOffers, ToldOffers(history), []Offer{last}); sent {
		t.Errorf("the model is told again: %s", letter.Text)
	}
}

// The size of an offer counts every line that told of it, those of one that
// went too, and the notices that wait.
func TestOfferSizes(t *testing.T) {
	t.Parallel()
	const one, two = `{"name":"fix.echo"}`, `{"name":"fix.echo","description":"new"}`
	notice := func(kind, text string) models.Message { return letterMessage(Letter{Kind: kind, Text: text}) }
	messages := []models.Message{
		notice(LetterToolsOffered, externalToolsText+"\n"+one+"\n- big has 90 tools"),
		notice("other", `{"name":"no.tool"}`),
		notice(LetterToolsOffered, changedToolsText+"\n"+two+"\n"+goneToolsText+"big.*"),
	}
	pending := []core.PendingNotice{{Message: notice(LetterToolsOffered, `{"name":"late.echo"}`)}, {Message: notice("other", `{"name":"no.tool"}`)}}
	want := map[string]int{"fix.echo": len(one+"\n") + len(two+"\n"), "big.*": len("- big has 90 tools"), "late.echo": len(`{"name":"late.echo"}`)}
	if got := OfferSizes(messages, pending); !maps.Equal(got, want) {
		t.Errorf("the sizes are %v, want %v", got, want)
	}
}
