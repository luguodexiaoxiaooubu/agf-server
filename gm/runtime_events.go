package gm

import (
	"io"
	"regexp"
	"strconv"
	"strings"

	"server/logging"
)

var (
	runtimeComponent = regexp.MustCompile("\\[(TCP|HTTP|STORE|Combat|MOH)\\][[:space:]]+([^\\r\\n]+)")
	runtimeUID       = regexp.MustCompile("(?i)\\buid[=: ]+([0-9]+)\\b")
	runtimeCommand   = regexp.MustCompile("(?i)\\b(?:cmd_id|cmdid|msgid)[=: ]+([0-9]+)\\b")
)

type runtimeEventWriter struct {
	events *logging.GMEventStream
}

// RuntimeLogWriter projects safe metadata from standard server diagnostics.
// The original log line and any payload or credential in it stay out of SSE.
func (s *Server) RuntimeLogWriter() io.Writer {
	return runtimeEventWriter{events: s.ops.events}
}

func (w runtimeEventWriter) Write(p []byte) (int, error) {
	for _, match := range runtimeComponent.FindAllStringSubmatch(string(p), -1) {
		line := strings.ToLower(strings.TrimSpace(match[2]))
		level := "error"
		message := ""
		switch {
		case strings.HasPrefix(line, "read error"):
			message = "读取失败"
		case strings.HasPrefix(line, "write error"):
			message = "写入失败"
		case strings.HasPrefix(line, "failed "), strings.HasPrefix(line, "error "),
			strings.HasPrefix(line, "panic"), strings.HasPrefix(line, "fatal"):
			message = "服务端错误"
		case strings.HasPrefix(line, "warn "), strings.HasPrefix(line, "warning"):
			level, message = "warn", "服务端告警"
		}
		if message != "" {
			w.events.ObserveGameEvent(match[1], level,
				runtimeEventNumber(runtimeUID, match[2]),
				runtimeEventNumber(runtimeCommand, match[2]), message)
		}
	}
	return len(p), nil
}

func runtimeEventNumber(pattern *regexp.Regexp, line string) int32 {
	match := pattern.FindStringSubmatch(line)
	if len(match) != 2 {
		return 0
	}
	value, err := strconv.ParseInt(match[1], 10, 32)
	if err != nil {
		return 0
	}
	return int32(value)
}
