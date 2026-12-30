package api

import (
	"fmt"
	"net/http"
	"time"

	"keepit/internal/accounts"
)

// events is the live update stream. A comment every half minute keeps proxies
// from closing a quiet connection.
func (s *server) events(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	stream, cancel := s.Events.Subscribe(user.ID)
	defer cancel()
	controller := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	fmt.Fprint(w, ": connected\n\n")
	if err := controller.Flush(); err != nil {
		return nil
	}
	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	for {
		var err error
		select {
		case <-r.Context().Done():
			return nil
		case <-s.Stopping.Done():
			return nil
		case event, open := <-stream:
			if !open {
				return nil
			}
			event = s.forStream(r, user.ID, event)
			_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.Name, event.Data)
		case <-ping.C:
			_, err = fmt.Fprint(w, ": ping\n\n")
		}
		if err != nil || controller.Flush() != nil {
			return nil // the client went away
		}
	}
}
