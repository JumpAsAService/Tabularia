package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// serveMetrics publishes GET /metrics on a listener of its own (MONITORING__METRICS_LISTEN), so
// that the public API never serves it; empty: nowhere. A port that cannot be taken is logged and
// stops nothing: the work matters more than its measures. The function returned closes it.
func serveMetrics(addr string, metrics http.Handler, log *slog.Logger) (stop func()) {
	if addr == "" {
		return func() {}
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		log.Error("the metrics are not published", "addr", addr, "err", err)
		return func() {}
	}
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", metrics)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 2 * time.Minute}
	log.Info("publishing the metrics", "addr", l.Addr().String())
	go func() {
		if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
			log.Error("the metrics are no longer published", "err", err)
		}
	}()
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if srv.Shutdown(ctx) != nil {
			_ = srv.Close() // a read in flight: nobody loses anything
		}
	}
}
