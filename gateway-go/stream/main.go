// The program of a stream consumer's pods (docs/specs/stream-service.md): a module of its own,
// without cgo, so the gateway stays without the Parquet writer. Its image is tabularia-stream
// (stream/Dockerfile); the gateway's orchestrator runs it, one Deployment per consumer that is
// on, with the environment internal/program/env.go reads.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/JumpAsAService/Tabularia/gateway-go/stream/internal/gateway"
	"github.com/JumpAsAService/Tabularia/gateway-go/stream/internal/program"
)

// version is the release's, set at the build (-X main.version)
var version = "dev"

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println("tabularia-stream " + version)
		return
	}
	env, err := program.LoadEnv(os.Getenv)
	if err != nil {
		log.Error("configuration", "err", err.Error())
		os.Exit(2)
	}
	if err := os.MkdirAll(env.DataDir, 0o700); err != nil {
		log.Error("data directory", "dir", env.DataDir, "err", err.Error())
		os.Exit(2)
	}
	limit := program.LimitMemory(os.Getenv, "/sys/fs/cgroup/memory.max")
	p := &program.Program{Env: env, Version: version, Gateway: gateway.New(env.GatewayURL, env.ConsumerID, env.PodToken),
		Open: program.OpenKafka, Log: log}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	log.Info("started", "consumer", env.ConsumerID, "memory_limit", limit, "version", version)
	err = p.Run(ctx)
	if errors.Is(err, gateway.ErrToken) {
		// the consumer's token was rotated: this pod is not its pod any more
		log.Error("stopped", "err", err.Error())
		os.Exit(1)
	}
	if err != nil {
		log.Error("stopped", "err", err.Error())
		os.Exit(1)
	}
	log.Info("stopped")
}
