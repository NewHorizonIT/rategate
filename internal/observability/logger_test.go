package observability

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestNewLogger(t *testing.T) {
	// The number of records left when one is logged at each of the four levels.
	for level, want := range map[string]int{"debug": 4, "info": 3, "warn": 2, "error": 1} {
		t.Run(level, func(t *testing.T) {
			var buf bytes.Buffer
			logger, err := NewLogger(&buf, level)
			if err != nil {
				t.Fatal(err)
			}
			logger.Debug("m", "k", "v")
			logger.Info("m", "k", "v")
			logger.Warn("m", "k", "v")
			logger.Error("m", "k", "v")

			lines := bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n"))
			if len(lines) != want {
				t.Errorf("got %d records, want %d:\n%s", len(lines), want, buf.String())
			}
			for _, line := range lines {
				var record map[string]any
				if err := json.Unmarshal(line, &record); err != nil {
					t.Fatalf("not JSON: %s", line)
				}
				if record["msg"] != "m" || record["k"] != "v" {
					t.Errorf("unexpected record: %s", line)
				}
			}
		})
	}
}

func TestNewLoggerInvalidLevel(t *testing.T) {
	if _, err := NewLogger(&bytes.Buffer{}, "verbose"); err == nil {
		t.Error("want an error for an unknown level")
	}
}
