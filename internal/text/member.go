package text

import (
	"bytes"
	"encoding/json"
)

// SplitMember returns the member key of a JSON object and the object without
// it. An object with no such member, or bytes that are not a JSON object, come
// back as they are with found false. The rest keeps no order of the members.
func SplitMember(object []byte, key string) (member json.RawMessage, rest []byte, found bool) {
	quoted, err := json.Marshal(key)
	if err != nil || !bytes.Contains(object, quoted) {
		return nil, object, false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(object, &fields) != nil {
		return nil, object, false
	}
	member, found = fields[key]
	if !found {
		return nil, object, false
	}
	delete(fields, key)
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(fields) != nil {
		return nil, object, false
	}
	return member, bytes.TrimSpace(buf.Bytes()), true
}
