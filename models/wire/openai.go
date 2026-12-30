package wire

import (
	"net/http"
)

// This file holds what the two wire APIs of OpenAI, Chat Completions and
// Responses, write the same way.

// bearerRequest finishes an encoded body as a Request of the OpenAI wire APIs:
// the call's cache key in the body field, and its API key as a bearer token.
func bearerRequest(call Call, body []byte, cacheKeyField string, newDecoder func() Decoder) (*Request, error) {
	body, err := withCacheKeyField(body, cacheKeyField, call.CacheKey)
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	if call.APIKey != "" {
		header.Set("Authorization", "Bearer "+call.APIKey)
	}
	return &Request{Body: body, Header: header, NewDecoder: newDecoder}, nil
}
