package wire

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"

	"github.com/jinhuang712/gotato/models"
)

// This file writes the body of a request. Every call sends the whole history,
// and each picture in it is megabytes, so the body is written once, in the
// place it stays in.

const (
	// fieldsRoom is about what the names and marks around one text, picture,
	// call or tool take.
	fieldsRoom = 128
	// escapesShare is the share of a text that is left for its escapes: a line
	// of code has a few characters that JSON writes as two or more.
	escapesShare = 4
	// spareShare is the share left free behind the body: the encoder wants a
	// quarter of what it wrote there, and texts may have more escapes than most.
	// With less, it moves the body to a place twice as large.
	spareShare = 3
)

// writeBody is payload, which was made of request, as encoding/json writes it.
func writeBody(payload any, request models.ModelRequest) ([]byte, error) {
	body := bytes.NewBuffer(make([]byte, 0, bodyRoom(request)))
	if err := jsonv2.MarshalWrite(body, payload, json.DefaultOptionsV1()); err != nil {
		return nil, fmt.Errorf("model: encode request: %w", err)
	}
	return body.Bytes(), nil
}

// bodyRoom is about the room that the body of request takes to be written in one
// place. A longer one is moved as it grows.
func bodyRoom(request models.ModelRequest) int {
	text, pictures, fields := len(request.SystemInstructions), 0, 1
	for _, tool := range request.Tools {
		text += len(tool.Description) + len(tool.InputSchema)
	}
	for _, message := range request.Messages {
		for _, part := range message.Parts {
			text += len(part.Text) + len(part.Signature)
			pictures += base64.StdEncoding.EncodedLen(len(part.Data))
		}
		for _, call := range message.ToolCalls {
			text += len(call.Arguments) + len(call.Signature)
		}
		fields += 1 + len(message.Parts) + len(message.ToolCalls)
	}
	body := text + text/escapesShare + pictures + (fields+len(request.Tools))*fieldsRoom
	return body + body/spareShare
}

// imageDataURL is an image Part that is written as a base64 data URL.
type imageDataURL models.ContentPart

// MarshalJSONTo implements jsonv2.MarshalerTo: it writes the picture into the
// body with no string of it in between.
func (u imageDataURL) MarshalJSONTo(body *jsontext.Encoder) error {
	url, err := jsontext.AppendQuote(body.AvailableBuffer(), "data:"+u.MIMEType+";base64,")
	if err != nil {
		return err
	}
	url = base64.StdEncoding.AppendEncode(url[:len(url)-len(`"`)], u.Data)
	return body.WriteValue(append(url, '"'))
}
