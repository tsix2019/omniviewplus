package api

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
)

// The heartbeat token in /api/v1/push/{token} is a credential: an internal
// error on that path logs the path without it.
func TestInternalErrorLogHidesPushToken(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	const token = "ovp_hb_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	for _, path := range []string{"/api/v1/push/" + token, "/api/v1/devices/7"} {
		writeError(httptest.NewRecorder(), httptest.NewRequest("POST", path, nil), errors.New("boom"))
	}
	out := buf.String()
	if strings.Contains(out, token) || !strings.Contains(out, "path=/api/v1/push/***") {
		t.Errorf("log of an internal error on a push path:\n%s", out)
	}
	if !strings.Contains(out, "path=/api/v1/devices/7") {
		t.Errorf("other paths must be logged as they are:\n%s", out)
	}
}
