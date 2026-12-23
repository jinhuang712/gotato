package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/jinhuang712/gotato/models"
)

// read decodes the request's JSON body into into. The body is one value with no
// unknown field, or absent, which leaves into as it is.
func (h *Handler) read(w http.ResponseWriter, r *http.Request, into any) error {
	body, err := h.readBody(w, r)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	switch err := decoder.Decode(into); {
	case errors.Is(err, io.EOF):
		return nil
	case err != nil:
		return refusal(models.CodeInvalidArgument, "invalid JSON body: %v", err)
	}
	// [CONTRACT] a request is not run on a body that says more than it was read for.
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return refusal(models.CodeInvalidArgument, "invalid JSON body: data after the JSON value")
	}
	return nil
}

// readBody returns the request's body, at most the Handler's bound of it.
func (h *Handler) readBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	if r.Body == nil {
		return nil, nil
	}
	// [SECURITY] a client cannot make the handler read a body past the cap.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.maxBody))
	if tooLarge, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return nil, refusal(codeBodyTooLarge, "the request body is larger than %d bytes", tooLarge.Limit)
	}
	if err != nil {
		return nil, refusal(models.CodeInvalidArgument, "the request body cannot be read: %v", err)
	}
	return body, nil
}
