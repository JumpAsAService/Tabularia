package api

import (
	"context"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/jobs"
)

// services/engine_panel_settings.py push_loop: the engine settings from the panel sent to the
// engine again every minute, so that they come back by themselves after Valkey empties or
// the engine restarts. Whoever is saving holds the lock: then the round skips.

// PUSH_EVERY; the lock is engineSettingsLock (engine_settings_write.go)
const engineSettingsPushEvery = 60 * time.Second

// After a round that failed: as a rule the engine is still starting, together with the gateway. Its processes wait 45
// seconds for the values (panel_settings.py, WAIT_AT_START) and then start without them, only to stop and start again.
// What does not pass in two minutes is not a start: then it is every minute, as ever.
const (
	engineSettingsRetry   = 5 * time.Second
	engineSettingsRetries = 24
)

// engineSettingsWait is how long until the next round, after so many failed in a row.
func engineSettingsWait(failed int) time.Duration {
	if failed == 0 || failed > engineSettingsRetries {
		return engineSettingsPushEvery
	}
	return engineSettingsRetry
}

func init() {
	RegisterJob("engine_settings_loop", func(d *Deps) jobs.Job {
		return jobs.Job{Order: 7, Loop: func(ctx context.Context) {
			failed := 0
			for ctx.Err() == nil {
				if _, err := engineSettingsRound(ctx, d); err != nil {
					failed++
					d.Log.Info("engine settings: not sent, retrying", "err", err, "seconds", engineSettingsWait(failed).Seconds())
				} else {
					failed = 0
				}
				if !jobs.Sleep(ctx, engineSettingsWait(failed)) {
					return
				}
			}
		}, Ticks: map[string]jobs.Tick{
			"engine_settings": func(ctx context.Context) (any, error) { return engineSettingsRound(ctx, d) },
		}}
	})
}
