package api

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A burst of wakes reads the branch once: a wake makes the round due only gitWakeGap after the
// last reading, and the minute's reading comes whatever happens.
func TestAWakeReadsTheBranchNoSoonerThanTheGap(t *testing.T) {
	checked := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *time.Time { v := checked.Add(d); return &v }
	for _, c := range []struct {
		name  string
		wake  *time.Time
		now   time.Duration
		wants bool
	}{
		{"no wake, within the minute", nil, 30 * time.Second, false},
		{"no wake, the minute passed", nil, gitFollowEvery, true},
		{"a wake just after the reading", at(time.Second), 2 * time.Second, false},
		{"a wake, the gap passed", at(time.Second), gitWakeGap, true},
		{"a wake before the reading", at(-time.Second), gitWakeGap, false},
	} {
		s := &gitSettings{FollowCheckedAt: &checked, FollowWakeAt: c.wake}
		if got := followDue(s, checked.Add(c.now)); got != c.wants {
			t.Errorf("%s: due %v, want %v", c.name, got, c.wants)
		}
	}
	if !followDue(&gitSettings{}, checked) {
		t.Error("never read: not due")
	}
}

// The same tip that failed is not cloned again at every wake: the webhooks of a busy
// repository's other branches would clone it every few seconds. A wake brings the retry
// forward, but not sooner than a minute after the failure.
func TestAWakeRetriesAFailedTipAtMostOnceAMinute(t *testing.T) {
	followTried.Lock()
	key, at, n := followTried.key, followTried.at, followTried.n
	followTried.Unlock()
	t.Cleanup(func() {
		followTried.Lock()
		followTried.key, followTried.at, followTried.n = key, at, n
		followTried.Unlock()
	})
	s := &gitSettings{URL: "https://git.example/flows.git", Branch: "main", Folder: "flows"}
	failed := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 4; i++ { // the fourth failure in a row: the wait is 8 minutes
		followTriedHead(s, "abc", failed, errors.New("the clone failed"))
	}
	wake := failed.Add(5 * time.Second)
	s.FollowWakeAt = &wake
	if followRetryDue(s, "abc", failed.Add(20*time.Second)) {
		t.Error("retried 20 seconds after the failure")
	}
	if !followRetryDue(s, "abc", failed.Add(gitFollowEvery)) {
		t.Error("a wake did not bring the retry forward")
	}
	s.FollowWakeAt = nil
	if followRetryDue(s, "abc", failed.Add(gitFollowEvery)) {
		t.Error("retried without a wake before the wait")
	}
	if !followRetryDue(s, "another tip", failed.Add(time.Second)) {
		t.Error("a new tip waits")
	}
}

// The webhooks are checked a few at a time; the others are told to come back later, without
// reading their body.
func TestTheWebhooksAreCheckedAFewAtATime(t *testing.T) {
	w := newTrashWorld(t)
	for i := 0; i < gitWebhookSlots; i++ {
		gitWebhookBusy <- struct{}{}
	}
	t.Cleanup(func() {
		for i := 0; i < gitWebhookSlots; i++ {
			<-gitWebhookBusy
		}
	})
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/git/webhook", bytes.NewReader([]byte(`{}`))))
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "10" {
		t.Fatalf("the fifth webhook at once: %d, Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}
}
