package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// liveAttackMap returns a snapshot of the current attack state across all
// running tasks: which agents are running which intents, which target assets
// they're anchored to, and aggregate stats. The live screen polls this for
// initial state and periodic healing alongside the SSE stream.
func (s *Server) liveAttackMap(w http.ResponseWriter, r *http.Request) {
	pg := s.m.PG()
	if pg == nil {
		writeErr(w, 503, "database not ready")
		return
	}
	snap, err := pg.BuildAttackMap()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, snap)
}

// globalActivityStream is a cross-task SSE stream: every activity from every
// running task. The live attack map subscribes once and sees everything.
func (s *Server) globalActivityStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")

	pg := s.m.PG()
	if pg == nil {
		http.Error(w, "database not ready", http.StatusServiceUnavailable)
		return
	}

	// Replay recent history so the client has context before going live.
	recent, err := pg.GlobalRecentActivity(200)
	if err == nil {
		for _, a := range recent {
			dto := activityDTO(a)
			b, _ := json.Marshal(dto)
			fmt.Fprintf(w, "id: %d\ndata: %s\n\n", a.ID, b)
			flusher.Flush()
		}
	}

	ch, unsub := s.engine.Broadcaster().SubscribeGlobal()
	defer unsub()

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case a := <-ch:
			dto := activityDTO(a)
			b, _ := json.Marshal(dto)
			fmt.Fprintf(w, "id: %d\ndata: %s\n\n", a.ID, b)
			flusher.Flush()
		}
	}
}
