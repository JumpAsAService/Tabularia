// Package program is the program of a consumer's pod (docs/specs/stream-service.md, «Piece
// 2»): it asks the gateway for its configuration, runs the loop that reads the topic into
// committed batches, reports what it is doing every half minute, and reads its configuration
// again when the gateway's answer to a report carries another revision.
package program

import (
	"errors"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

// Env is what the pod reads of its environment: the orchestrator sets it.
type Env struct {
	// STREAM__CONSUMER_ID: the consumer this pod reads for
	ConsumerID int64
	// STREAM__GATEWAY_URL: the gateway's address inside the cluster (its Service)
	GatewayURL string
	// STREAM__POD_TOKEN: the consumer's pod token, from its Secret
	PodToken string
	// STREAM__PASSWORD: the Kafka connection's password, from the same Secret; empty without SASL
	Password string
	// STREAM__DATA_DIR: where a batch's file is written, the pod's emptyDir
	DataDir string
	// STREAM__REPORT_SECONDS: how often the pod reports (and polls)
	ReportEvery time.Duration
	// HOSTNAME: the pod's name, in its report and its logs
	PodName string
}

// LoadEnv reads the environment; the errors name the variables.
func LoadEnv(env func(string) string) (Env, error) {
	var problems []string
	str := func(name, def string) string {
		if v := strings.TrimSpace(env(name)); v != "" {
			return v
		}
		return def
	}
	e := Env{
		GatewayURL: strings.TrimRight(str("STREAM__GATEWAY_URL", ""), "/"),
		PodToken:   str("STREAM__POD_TOKEN", ""),
		Password:   env("STREAM__PASSWORD"), // as it is: a password may begin or end with a space
		DataDir:    str("STREAM__DATA_DIR", "/data"),
		PodName:    str("HOSTNAME", "stream-consumer"),
	}
	id, err := strconv.ParseInt(str("STREAM__CONSUMER_ID", ""), 10, 64)
	if err != nil || id < 1 {
		problems = append(problems, "STREAM__CONSUMER_ID: the consumer's id is required")
	}
	e.ConsumerID = id
	if e.GatewayURL == "" {
		problems = append(problems, "STREAM__GATEWAY_URL: the gateway's address is required")
	}
	if e.PodToken == "" {
		problems = append(problems, "STREAM__POD_TOKEN: the pod token is required")
	}
	seconds := 30
	if v := str("STREAM__REPORT_SECONDS", ""); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 5 || n > 600 {
			problems = append(problems, "STREAM__REPORT_SECONDS: a whole number from 5 to 600")
		} else {
			seconds = n
		}
	}
	e.ReportEvery = time.Duration(seconds) * time.Second
	if len(problems) > 0 {
		return e, errors.New(strings.Join(problems, "; "))
	}
	return e, nil
}

// LimitMemory sets Go's memory limit at 80% of the container's (cgroup v2), unless GOMEMLIMIT
// says otherwise; it returns the limit set, 0 when none.
func LimitMemory(env func(string) string, cgroupFile string) int64 {
	if env("GOMEMLIMIT") != "" {
		return 0
	}
	b, err := os.ReadFile(cgroupFile)
	if err != nil {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil || n <= 0 {
		return 0 // "max": no limit
	}
	limit := n * 8 / 10
	debug.SetMemoryLimit(limit)
	return limit
}
