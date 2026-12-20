package server

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/http"

	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

type sseWriter struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

// newSSE sends Starlette's text/event-stream content type, which gains "; charset=utf-8" like every text/* type.
func newSSE(w http.ResponseWriter) (*sseWriter, error) {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	// nginx-style proxies hold a response back until it is complete unless told otherwise.
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	e := &sseWriter{w: w, rc: http.NewResponseController(w)}
	if err := e.rc.Flush(); err != nil {
		return nil, err
	}
	return e, nil
}

// errClientGone marks a write that failed once the response had started: the client closed the connection.
var errClientGone = errors.New("client went away")

func (e *sseWriter) send(event string, data any) error {
	body, err := models.Marshal(data, jsontext.EscapeForJS(true))
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(e.w, "event: %s\ndata: %s\n\n", event, body); err != nil {
		return fmt.Errorf("%w: %w", errClientGone, err)
	}
	if err := e.rc.Flush(); err != nil {
		return fmt.Errorf("%w: %w", errClientGone, err)
	}
	return nil
}
