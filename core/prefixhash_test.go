package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"hash/maphash"
	"reflect"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// wholePrefixHash is the prefix hash by its definition: the digest of the
// system part, the tools, and the JSON array of every Message but the last.
func wholePrefixHash(t *testing.T, request models.ModelRequest) string {
	t.Helper()
	tools, err := json.Marshal(request.Tools)
	if err != nil {
		t.Fatal(err)
	}
	data := slices.Concat([]byte(request.SystemInstructions), []byte{0}, tools, []byte{0})
	if len(request.Messages) > 1 {
		messages, err := json.Marshal(request.Messages[:len(request.Messages)-1])
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, messages...)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:prefixHashLength]
}

// The digest of a Run gives each request the hash that the definition gives it
// alone, whether the request goes on from the one before it or not.
func TestPrefixDigestIsTheHashOfEachRequestAlone(t *testing.T) {
	t.Parallel()
	picture := models.Message{Role: models.RoleUser, Parts: []models.ContentPart{
		{Kind: models.ContentKindText, Text: "<look> & \u2028 \xff"}, {Kind: models.ContentKindImage, MIMEType: "image/png", Data: []byte{0, 1, 2}},
	}}
	call := models.Message{Role: models.RoleAssistant, Parts: []models.ContentPart{}, ToolCalls: []models.ToolCall{{ID: "c", ToolID: "t", Arguments: []byte(`{"a":1}`)}}}
	result := models.Message{Role: models.RoleToolResult, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "ok"}}, ToolResult: &models.ToolResult{CallID: "c", Status: models.ToolResultStatusOK}}
	other := models.UserMessage("another")
	tools := []models.ToolSpec{{ID: "t", InputSchema: []byte(`{}`)}}
	request := func(system string, tools []models.ToolSpec, messages ...models.Message) models.ModelRequest {
		return models.ModelRequest{SystemInstructions: system, Tools: tools, Messages: messages}
	}
	var digest prefixDigest
	for _, step := range []struct {
		name    string
		request models.ModelRequest
	}{
		{"no Message", request("s", tools)},
		{"one Message, which is no prefix", request("s", tools, picture)},
		{"a call and its result", request("s", tools, picture, call, result)},
		{"the same again", request("s", tools, picture, call, result)},
		{"one more", request("s", tools, picture, call, result, other)},
		{"a history that shrank", request("s", tools, picture, call)},
		{"a history that was rewritten", request("s", tools, other, call, result, other)},
		{"another instruction", request("S", tools, other, call, result, other)},
		{"other tools", request("S", nil, other, call, result, other)},
		{"nothing again", request("S", nil)},
	} {
		if got, want := digest.of(step.request), wholePrefixHash(t, step.request); got != want {
			t.Errorf("%s: the hash is %s, want %s", step.name, got, want)
		}
	}
}

// Whatever the model reads of a Message counts in its fingerprint: a field that
// ForModel keeps and the fingerprint forgot would leave the hash of an earlier
// request in place.
func TestFingerprintCoversWhatTheModelReads(t *testing.T) {
	t.Parallel()
	var full models.Message
	fill(reflect.ValueOf(&full).Elem())
	full.Role, full.StopReason = models.RoleAssistant, models.StopReasonEndTurn
	seed := maphash.MakeSeed()
	reduced := func(m models.Message) (encoded string, mark uint64) {
		sent := ForModel([]models.Message{m})[0]
		raw, err := json.Marshal(sent)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw), fingerprint(seed, sent)
	}
	encoded, mark := reduced(full)
	counted := 0
	eachLeaf(reflect.ValueOf(&full).Elem(), "Message", func(path string, leaf reflect.Value) {
		was := reflect.New(leaf.Type()).Elem()
		was.Set(leaf)
		change(leaf)
		other, otherMark := reduced(full)
		leaf.Set(was)
		if other == encoded {
			return
		}
		counted++
		if otherMark == mark {
			t.Errorf("%s reaches the model and not the fingerprint", path)
		}
	})
	if counted < 10 {
		t.Errorf("%d fields reach the model: the test changes too few", counted)
	}
}

// fill gives every field under v a value: one element for a list, and a value
// for a pointer.
func fill(v reflect.Value) {
	switch v.Kind() {
	case reflect.Struct:
		for _, field := range v.Fields() {
			fill(field)
		}
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem())
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(v.Index(0))
	default:
		change(v)
	}
}

// eachLeaf calls visit with every field under v that holds one value.
func eachLeaf(v reflect.Value, path string, visit func(string, reflect.Value)) {
	switch v.Kind() {
	case reflect.Struct:
		for named, field := range v.Fields() {
			eachLeaf(field, path+"."+named.Name, visit)
		}
	case reflect.Pointer:
		eachLeaf(v.Elem(), path, visit)
	case reflect.Slice:
		eachLeaf(v.Index(0), path, visit)
	default:
		visit(path, v)
	}
}

// change gives v, which holds one value, another.
func change(v reflect.Value) {
	switch v.Kind() {
	case reflect.String:
		v.SetString(v.String() + "x")
	case reflect.Bool:
		v.SetBool(!v.Bool())
	case reflect.Int:
		v.SetInt(v.Int() + 1)
	case reflect.Uint8, reflect.Uint64:
		v.SetUint(v.Uint() + 1)
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
	default:
		panic("change: a field of the kind " + v.Kind().String())
	}
}
