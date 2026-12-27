package api

import "testing"

// A gateway that comes up before the engine sends the settings as soon as it answers, within the
// 45 seconds its processes wait for them; one that fails for good is not asked all the time.
func TestEngineSettingsAreSentAgainSoon(t *testing.T) {
	for failed, want := range map[int]any{0: engineSettingsPushEvery, 1: engineSettingsRetry, engineSettingsRetries: engineSettingsRetry, engineSettingsRetries + 1: engineSettingsPushEvery} {
		if got := engineSettingsWait(failed); got != want {
			t.Errorf("%d: %v, want %v", failed, got, want)
		}
	}
}
