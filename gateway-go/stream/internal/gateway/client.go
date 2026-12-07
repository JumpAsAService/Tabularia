// Package gateway is the pod's side of the gateway (docs/specs/stream-consumers.md, «A batch» and
// «Piece 3»): its configuration; a batch begun, its file uploaded with the link it gets, and
// committed; its report, whose answer is its poll. Every refusal of a batch comes with the
// offsets the gateway has recorded, so the pod always knows where its datasource is.
package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/stream/internal/rows"
)

// Why a batch is refused with a 409.
const (
	Busy    = "busy"    // a compaction of the datasource is running: the same commit again, later
	Full    = "full"    // the datasource has too many parts and the gateway is merging them: as Busy
	Paused  = "paused"  // the consumer is not on
	Expired = "expired" // the batch waited too long: begin another for the same file
	Stale   = "stale"   // the batch did not start at the recorded offsets
)

// Begun is a batch that may be uploaded.
type Begun struct {
	Batch     string `json:"batch"`
	UploadURL string `json:"upload_url"`
	// RejectsUploadURL is where the messages set aside go. It is missing from a gateway that
	// does not know of them, or for a consumer without its second datasource: the pod then
	// cannot set a message aside and stops on it, as it did before.
	RejectsUploadURL string `json:"rejects_upload_url"`
	ExpiresIn        int    `json:"expires_in"`
}

// Commit is what the pod says of the batch it uploaded.
type Commit struct {
	Rows     int64           `json:"rows"`     // may be 0 when Rejected is not
	Rejected int64           `json:"rejected"` // the messages set aside, in the second file
	From     map[int32]int64 `json:"from"`
	To       map[int32]int64 `json:"to"`
}

// Committed is a batch that is in the datasource.
type Committed struct {
	Rows     int64           `json:"rows"`
	Rejected int64           `json:"rejected"`
	Parts    int64           `json:"parts"`
	Offsets  map[int32]int64 `json:"offsets"`
}

// Refusal is a batch refused by the gateway.
type Refusal struct {
	Status  int             `json:"-"`
	Code    string          `json:"code"`
	Detail  string          `json:"detail"`
	Offsets map[int32]int64 `json:"offsets"`
}

func (r *Refusal) Error() string {
	if r.Code != "" {
		return fmt.Sprintf("the gateway refused the batch (%s): %s", r.Code, r.Detail)
	}
	return fmt.Sprintf("the gateway refused the batch (%d): %s", r.Status, r.Detail)
}

// Client speaks to the gateway as the pod of one consumer.
type Client struct {
	Base     string // the gateway's address inside the cluster
	Consumer int64
	Token    string
	HTTP     *http.Client // the gateway's; a link to the storage is followed with Storage
	Storage  *http.Client
}

// New is a client with timeouts fit for a commit (which waits for the engine) and an upload.
func New(base string, consumer int64, token string) *Client {
	return &Client{Base: strings.TrimRight(base, "/"), Consumer: consumer, Token: token,
		HTTP: &http.Client{Timeout: 90 * time.Second}, Storage: &http.Client{Timeout: 15 * time.Minute}}
}

func (c *Client) post(ctx context.Context, path string, body any, into any) (*Refusal, error) {
	return c.call(ctx, http.MethodPost, path, body, into)
}

func (c *Client) call(ctx context.Context, method, path string, body any, into any) (*Refusal, error) {
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("%s/internal/stream-consumers/%d%s", c.Base, c.Consumer, path), payload)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	switch {
	case res.StatusCode == http.StatusOK:
		return nil, json.Unmarshal(raw, into)
	case res.StatusCode >= 500:
		// the gateway in trouble: not an answer about the batch, to be asked again
		return nil, fmt.Errorf("the gateway answered %d", res.StatusCode)
	}
	ref := &Refusal{Status: res.StatusCode}
	if json.Unmarshal(raw, ref) != nil || ref.Detail == "" {
		ref.Detail = strings.TrimSpace(string(raw))
	}
	return ref, nil
}

// Begin opens a batch.
func (c *Client) Begin(ctx context.Context) (*Begun, *Refusal, error) {
	var b Begun
	ref, err := c.post(ctx, "/batches", nil, &b)
	if ref != nil || err != nil {
		return nil, ref, err
	}
	if b.Batch == "" || b.UploadURL == "" {
		return nil, nil, fmt.Errorf("the gateway began a batch without a name or a link")
	}
	return &b, nil, nil
}

// Upload puts the batch's file where its link says.
func (c *Client) Upload(ctx context.Context, link, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, link, f)
	if err != nil {
		return err
	}
	req.ContentLength = info.Size() // a signed link takes no chunked body
	res, err := c.Storage.Do(req)
	if err != nil {
		// not the link: its query is a signature, and the error goes into the pod's report
		var uerr *url.Error
		if errors.As(err, &uerr) {
			return fmt.Errorf("%s to the storage: %w", uerr.Op, uerr.Err)
		}
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("the storage answered %d to the upload", res.StatusCode)
	}
	return nil
}

// Commit commits the batch.
// A batch with messages set aside is committed at a route of its own: a gateway of before (one
// replica of it, during an upgrade) does not know it and answers 404 «Not Found», which is tried
// again, instead of committing the rows and losing the messages set aside without a word.
func (c *Client) Commit(ctx context.Context, batch string, in Commit) (*Committed, *Refusal, error) {
	var done Committed
	path := "/batches/" + batch + "/commit"
	if in.Rejected > 0 {
		path = "/batches/" + batch + "/commit-with-rejected"
	}
	ref, err := c.post(ctx, path, in, &done)
	if ref != nil && in.Rejected > 0 && ref.Status == http.StatusNotFound && ref.Detail == "Not Found" {
		return nil, nil, fmt.Errorf("the gateway does not commit messages set aside yet (an upgrade under way)")
	}
	if ref != nil || err != nil {
		return nil, ref, err
	}
	return &done, nil, nil
}

// Connection is how the pod reaches the brokers: the connection's options without its password.
type Connection struct {
	Servers   []string `json:"servers"`
	Security  string   `json:"security"`
	Mechanism string   `json:"mechanism"`
	Username  string   `json:"username"`
	VerifyTLS bool     `json:"verify_tls"`
	CACert    string   `json:"ca_cert"`
}

// Config is the pod's configuration: what it reads with, and where the datasource is.
type Config struct {
	State    string        `json:"state"`
	Revision string        `json:"revision"`
	Topic    string        `json:"topic"`
	Format   string        `json:"format"`
	Columns  []rows.Column `json:"columns"`
	Batch    struct {
		Rows    int64 `json:"rows"`
		Seconds int64 `json:"seconds"`
	} `json:"batch"`
	Start struct {
		Where string     `json:"where"`
		At    *time.Time `json:"at"`
	} `json:"start"`
	Group      string          `json:"group"`
	Connection Connection      `json:"connection"`
	Offsets    map[int32]int64 `json:"offsets"`
}

// The state of a consumer whose pod reads.
const Active = "active"

// ErrToken is the gateway refusing the pod's token: it was rotated, and this pod is not the
// consumer's any more.
var ErrToken = errors.New("the gateway refuses this pod's token")

// Config asks for the pod's configuration. A refusal (409) says why the pod cannot read.
func (c *Client) Config(ctx context.Context) (*Config, *Refusal, error) {
	var cfg Config
	ref, err := c.call(ctx, http.MethodGet, "/config", nil, &cfg)
	if err != nil || ref != nil {
		return nil, ref, tokenRefused(ref, err)
	}
	return &cfg, nil, nil
}

// Offsets are the recorded offsets, from the configuration.
func (c *Client) Offsets(ctx context.Context) (map[int32]int64, error) {
	cfg, ref, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	if ref != nil {
		return nil, ref
	}
	if cfg.Offsets == nil {
		cfg.Offsets = map[int32]int64{}
	}
	return cfg.Offsets, nil
}

// Stopped is the message the pod stopped at.
type Stopped struct {
	Partition int32  `json:"partition"`
	Offset    int64  `json:"offset"`
	Reason    string `json:"reason"`
}

// Report is what the pod says of itself.
type Report struct {
	Doing       string          `json:"doing"`
	Waiting     string          `json:"waiting"`
	Error       string          `json:"error"`
	Stopped     *Stopped        `json:"stopped"`
	Lag         map[int32]int64 `json:"lag"`
	Batches     int64           `json:"batches"`
	Rows        int64           `json:"rows"`
	Rejected    int64           `json:"rejected"`
	LastBatchAt *time.Time      `json:"last_batch_at"`
	Pod         string          `json:"pod"`
	Version     string          `json:"version"`
	StartedAt   *time.Time      `json:"started_at"`
	Revision    string          `json:"revision"`
}

// Polled is the answer to a report: the consumer's state and revision now.
type Polled struct {
	State    string `json:"state"`
	Revision string `json:"revision"`
}

// Report sends the pod's report and returns the poll.
func (c *Client) Report(ctx context.Context, r Report) (*Polled, error) {
	var p Polled
	ref, err := c.post(ctx, "/report", r, &p)
	if err != nil || ref != nil {
		if err := tokenRefused(ref, err); err != nil {
			return nil, err
		}
		return nil, ref
	}
	return &p, nil
}

// tokenRefused is ErrToken for a 401, the error otherwise.
func tokenRefused(ref *Refusal, err error) error {
	if ref != nil && ref.Status == http.StatusUnauthorized {
		return ErrToken
	}
	return err
}
