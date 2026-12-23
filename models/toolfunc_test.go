package models

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"
)

type recursiveList []recursiveList
type recursiveMap map[string]recursiveMap

func TestFuncToolRejectsRecursiveSliceAndMap(t *testing.T) {
	type withList struct {
		Items recursiveList `json:"items"`
	}
	if _, err := NewFuncTool("list", "", func(_ context.Context, _ withList) (string, error) { return "", nil }); !IsCode(err, CodeInvalidArgument) {
		t.Fatalf("recursive slice = %v, want invalid_argument", err)
	}
	type withMap struct {
		Items recursiveMap `json:"items"`
	}
	if _, err := NewFuncTool("map", "", func(_ context.Context, _ withMap) (string, error) { return "", nil }); !IsCode(err, CodeInvalidArgument) {
		t.Fatalf("recursive map = %v, want invalid_argument", err)
	}
}

func TestFuncToolRejectsUnsupportedJSONOptions(t *testing.T) {
	type stringly struct {
		Count int `json:"count,string"`
	}
	if _, err := NewFuncTool("stringly", "", func(_ context.Context, _ stringly) (string, error) { return "", nil }); !IsCode(err, CodeInvalidArgument) {
		t.Fatalf(`json:",string" = %v, want invalid_argument`, err)
	}
}

func TestFuncToolStringOutputBecomesText(t *testing.T) {
	tool, err := NewFuncToolWithProgress("say", "Say something.", func(_ context.Context, _ struct{}, progress ToolProgressFunc) (string, error) {
		progress("working")
		return "spoken", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	updates := 0
	result, err := tool.Execute(context.Background(), ToolUse{}, func(string) { updates++ })
	if err != nil {
		t.Fatal(err)
	}
	if updates != 1 {
		t.Fatalf("progress updates = %d", updates)
	}
	if result.Status != ToolResultStatusOK || len(result.Content) != 1 || result.Content[0].Kind != ContentKindText || result.Content[0].Text != "spoken" {
		t.Fatalf("result = %+v", result)
	}
}

type embeddedPrivateFields struct {
	Value string `json:"value"`
}

type withEmbeddedPrivate struct {
	embeddedPrivateFields

	Name string `json:"name"`
}

type byteArrayInput struct {
	Hash [4]byte `json:"hash"`
	Blob []byte  `json:"blob,omitempty"`
}

func TestFuncToolSchemaForByteArraysAndEmbeddedUnexported(t *testing.T) {
	arrays, err := NewFuncTool("bytes", "", func(_ context.Context, _ byteArrayInput) (string, error) { return "", nil })
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(arrays.Spec().InputSchema, &schema); err != nil {
		t.Fatal(err)
	}
	properties, _ := schema["properties"].(map[string]any)
	hash, _ := properties["hash"].(map[string]any)
	if hash["type"] != "array" {
		t.Fatalf("[4]byte schema = %#v", hash)
	}
	items, _ := hash["items"].(map[string]any)
	if items["type"] != "integer" {
		t.Fatalf("[4]byte items = %#v", hash["items"])
	}
	blob, _ := properties["blob"].(map[string]any)
	if blob["type"] != "string" {
		t.Fatalf("[]byte schema = %#v", blob)
	}

	embedded, err := NewFuncTool("embedded", "", func(_ context.Context, _ withEmbeddedPrivate) (string, error) { return "", nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(embedded.Spec().InputSchema, &schema); err != nil {
		t.Fatal(err)
	}
	promoted, _ := schema["properties"].(map[string]any)
	if len(promoted) != 2 {
		t.Fatalf("promoted properties = %#v", promoted)
	}
	if _, ok := promoted["value"]; !ok {
		t.Fatal("exported field of an embedded unexported struct was dropped")
	}
}

type stringlyInput struct {
	At      time.Time `json:"at"`
	Address net.IP    `json:"address,omitempty"`
}

func TestFuncToolMapsStringLikeTypes(t *testing.T) {
	tool, err := NewFuncTool("schedule", "Schedule something.", func(_ context.Context, in stringlyInput) (string, error) {
		return in.At.Format(time.RFC3339), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(tool.Spec().InputSchema, &schema); err != nil {
		t.Fatal(err)
	}
	properties, _ := schema["properties"].(map[string]any)
	at, _ := properties["at"].(map[string]any)
	if at["type"] != "string" || at["format"] != "date-time" {
		t.Fatalf("time.Time schema = %#v", at)
	}
	address, _ := properties["address"].(map[string]any)
	if address["type"] != "string" {
		t.Fatalf("net.IP schema = %#v", address)
	}
	result, err := tool.Execute(context.Background(), ToolUse{Arguments: []byte(`{"at":"2026-09-01T10:00:00Z"}`)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Content[0].Text != "2026-09-01T10:00:00Z" {
		t.Fatalf("decoded time = %+v", result.Content)
	}
}
