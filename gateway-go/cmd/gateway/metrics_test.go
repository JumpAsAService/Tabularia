package main

import (
	"bytes"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestServeMetrics(t *testing.T) {
	var logged bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logged, nil))
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "figures") })

	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := free.Addr().String()
	// the port is taken: said in the log, and nothing else happens
	serveMetrics(addr, h, log)()
	if !strings.Contains(logged.String(), "not published") {
		t.Errorf("a busy port is not in the log: %s", logged.String())
	}
	_ = free.Close()

	stop := serveMetrics(addr, h, log)
	for path, want := range map[string]int{"/metrics": 200, "/": 404, "/health": 404} {
		res, err := http.Get("http://" + addr + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("%s: %d, want %d", path, res.StatusCode, want)
		}
	}
	stop()
	if c, err := net.Dial("tcp", addr); err == nil {
		_ = c.Close()
		t.Error("the port is still open after the stop")
	}
	serveMetrics("", h, log)()
}
