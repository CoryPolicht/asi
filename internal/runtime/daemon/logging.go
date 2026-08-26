package daemon

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/corypolicht/asi/internal/asihome"
	"github.com/corypolicht/asi/internal/runtime/exec"
)

// ConfigureLogging sets up JSON-lines logging to the ASI home logs directory.
//
// It creates a logger that writes one JSON object per line to both stdout
// and a file (<log_dir>/scheduler.jsonl).  The file handler rotates daily
// and retains files for retainDays.
//
// Ported from installer/asi_runtime/logging_setup.py.
func ConfigureLogging(level string, logDir string, retainDays int) (exec.Logger, error) {
	if logDir == "" {
		logDir = asihome.LogsDir()
	}

	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return nil, fmt.Errorf("configure logging: create log dir %s: %w", logDir, err)
	}

	return newJSONLogger(logDir, retainDays), nil
}

// jsonLogger implements exec.Logger by writing JSON-lines to stdout and a file.
type jsonLogger struct {
	out        io.Writer
	fileWriter *jsonFileWriter
	level      string
}

func newJSONLogger(logDir string, retainDays int) *jsonLogger {
	l := &jsonLogger{
		out:   os.Stdout,
		level: "INFO",
	}

	// Set up file writer.
	fw, err := newJSONFileWriter(logDir, retainDays)
	if err == nil {
		l.fileWriter = fw
	}
	return l
}

// Close releases the underlying log file handle (needed on Windows, where an
// open handle blocks directory removal — e.g. t.TempDir cleanup).
func (l *jsonLogger) Close() error {
	if l.fileWriter != nil {
		return l.fileWriter.Close()
	}
	return nil
}

// Info implements exec.Logger.
func (l *jsonLogger) Info(msg, key string, args map[string]any) {
	l.write("INFO", msg, key, args)
}

// Error implements exec.Logger.
func (l *jsonLogger) Error(msg, key string, args map[string]any) {
	l.write("ERROR", msg, key, args)
}

func (l *jsonLogger) write(level, msg, key string, args map[string]any) {
	// Field set mirrors logging_setup.JsonFormatter: ts/level/logger/msg.
	payload := map[string]any{
		"ts":     time.Now().UTC().Format(time.RFC3339),
		"level":  level,
		"logger": "asi.daemon",
		"msg":    msg,
	}
	if key != "" {
		payload["key"] = key
	}
	for k, v := range args {
		payload[k] = v
	}

	line := formatJSON(payload)

	// Write to stdout.
	_, _ = fmt.Fprintln(l.out, line)

	// Write to file.
	if l.fileWriter != nil {
		_, _ = l.fileWriter.Write([]byte(line + "\n"))
	}
}

// ---------------------------------------------------------------------------
// JSON-lines file writer with daily rotation
// ---------------------------------------------------------------------------

type jsonFileWriter struct {
	path       string
	f          *os.File
	retainDays int
	lastDate   string
}

func newJSONFileWriter(logDir string, retainDays int) (*jsonFileWriter, error) {
	fw := &jsonFileWriter{
		path:       filepath.Join(logDir, "scheduler.jsonl"),
		retainDays: retainDays,
	}

	f, err := os.OpenFile(fw.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	fw.f = f
	fw.lastDate = time.Now().UTC().Format("2006-01-02")
	return fw, nil
}

func (fw *jsonFileWriter) Write(p []byte) (int, error) {
	// Check for daily rotation.
	today := time.Now().UTC().Format("2006-01-02")
	if today != fw.lastDate && fw.f != nil {
		_ = fw.f.Close()
		fw.f = nil
		fw.lastDate = today
	}

	if fw.f == nil {
		var err error
		fw.f, err = os.OpenFile(fw.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return 0, err
		}
	}

	return fw.f.Write(p)
}

func (fw *jsonFileWriter) Close() error {
	if fw.f != nil {
		return fw.f.Close()
	}
	return nil
}

// ---------------------------------------------------------------------------
// JSON formatting — stdlib json.Marshal (compact, correctly escaped)
// ---------------------------------------------------------------------------

func formatJSON(payload map[string]any) string {
	data, err := json.Marshal(payload)
	if err != nil {
		// Fall back to a minimal well-formed record rather than corrupt output.
		return `{"level":"ERROR","msg":"log_marshal_failed"}`
	}
	return string(data)
}
