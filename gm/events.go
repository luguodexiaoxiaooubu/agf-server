package gm

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"server/logging"
)

const gmMaxQueryLength = 64

type gmEventFilter struct {
	uid    int32
	cmd    int32
	level  string
	hasUID bool
	hasCmd bool
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	filter, err := parseGMEventFilter(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s == nil || s.ops == nil || s.ops.events == nil {
		writeError(w, http.StatusServiceUnavailable, "events unavailable")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	backlog, events, cancel := s.ops.events.Subscribe(r.Context())
	defer cancel()

	controller := http.NewResponseController(w)
	if err := controller.SetWriteDeadline(time.Now().Add(30 * time.Second)); err != nil && !errorsIsNotSupported(err) {
		return
	}
	w.WriteHeader(http.StatusOK)
	if _, err := io.WriteString(w, "retry: 3000\n: connected\n\n"); err != nil {
		return
	}
	if err := controller.Flush(); err != nil {
		return
	}

	for _, event := range backlog {
		if filter.matches(event) {
			if err := writeSSEEvent(w, controller, event); err != nil {
				return
			}
		}
	}

	heartbeat := time.NewTicker(10 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case event, ok := <-events:
			if !ok {
				return
			}
			if filter.matches(event) {
				if err := writeSSEEvent(w, controller, event); err != nil {
					return
				}
			}
		case <-heartbeat.C:
			if err := controller.SetWriteDeadline(time.Now().Add(30 * time.Second)); err != nil && !errorsIsNotSupported(err) {
				return
			}
			if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil {
				return
			}
			if err := controller.Flush(); err != nil {
				return
			}
		}
	}
}

func parseGMEventFilter(r *http.Request) (gmEventFilter, error) {
	var filter gmEventFilter
	query := r.URL.Query()
	if rawUID, present := query["uid"]; present {
		if len(rawUID) != 1 {
			return filter, fmt.Errorf("invalid uid")
		}
		if strings.TrimSpace(rawUID[0]) != "" {
			value, err := strconv.ParseInt(strings.TrimSpace(rawUID[0]), 10, 32)
			if err != nil || value < 0 {
				return filter, fmt.Errorf("invalid uid")
			}
			filter.uid = int32(value)
			filter.hasUID = true
		}
	}
	if rawCmd, present := query["cmd"]; present {
		if len(rawCmd) != 1 {
			return filter, fmt.Errorf("invalid cmd")
		}
		if strings.TrimSpace(rawCmd[0]) != "" {
			value, err := strconv.ParseInt(strings.TrimSpace(rawCmd[0]), 10, 32)
			if err != nil || value < 0 {
				return filter, fmt.Errorf("invalid cmd")
			}
			filter.cmd = int32(value)
			filter.hasCmd = true
		}
	}
	if rawLevel, present := query["level"]; present {
		if len(rawLevel) != 1 {
			return filter, fmt.Errorf("invalid level")
		}
		filter.level = strings.ToLower(strings.TrimSpace(rawLevel[0]))
		if len(filter.level) > gmMaxQueryLength {
			return filter, fmt.Errorf("invalid level")
		}
	}
	return filter, nil
}

func (f gmEventFilter) matches(event logging.GMEvent) bool {
	if f.hasUID && event.UID != f.uid {
		return false
	}
	if f.hasCmd && event.Cmd != f.cmd {
		return false
	}
	if f.level != "" && strings.ToLower(event.Level) != f.level {
		return false
	}
	return true
}

func writeSSEEvent(w http.ResponseWriter, controller *http.ResponseController, event logging.GMEvent) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	if err := controller.SetWriteDeadline(time.Now().Add(30 * time.Second)); err != nil && !errorsIsNotSupported(err) {
		return err
	}
	writer := bufio.NewWriter(w)
	if _, err := fmt.Fprintf(writer, "event: event\ndata: %s\n\n", data); err != nil {
		return err
	}
	if err := writer.Flush(); err != nil {
		return err
	}
	return controller.Flush()
}

func errorsIsNotSupported(err error) bool {
	return errors.Is(err, http.ErrNotSupported)
}
