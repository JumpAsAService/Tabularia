// Package gateway is the pod's side of a batch (docs/specs/stream-consumers.md, «A batch»): it
// begins one, uploads its file with the link it gets, and commits it. Every refusal comes with
// the offsets the gateway has recorded, so the pod always knows where its datasource is.
package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// Why a batch is refused with a 409.
const (
	Busy    = "busy"    // a compaction of the datasource is running: the same commit again, later
	Paused  = "paused"  // the consumer is not on
	Expired = "expired" // the batch waited too long: begin another for the same file
	Stale   = "stale"   // the batch did not start at the recorded offsets
)

// Begun is a batch that may be uploaded.
type Begun struct {
	Batch     string `json:"batch"`
	UploadURL string `json:"upload_url"`
	ExpiresIn int    `json:"expires_in"`
}

// Commit is what the pod says of the batch it uploaded.
type Commit struct {
	Rows int64           `json:"rows"`
	From map[int32]int64 `json:"from"`
	To   map[int32]int64 `json:"to"`
}

// Committed is a batch that is in the datasource.
type Committed struct {
	Rows    int64           `json:"rows"`
	Parts   int64           `json:"parts"`
	Offsets map[int32]int64 `json:"offsets"`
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
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/internal/stream-consumers/%d%s", c.Base, c.Consumer, path), payload)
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
func (c *Client) Upload(ctx context.Context, url, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, f)
	if err != nil {
		return err
	}
	req.ContentLength = info.Size() // a signed link takes no chunked body
	res, err := c.Storage.Do(req)
	if err != nil {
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
func (c *Client) Commit(ctx context.Context, batch string, in Commit) (*Committed, *Refusal, error) {
	var done Committed
	ref, err := c.post(ctx, "/batches/"+batch+"/commit", in, &done)
	if ref != nil || err != nil {
		return nil, ref, err
	}
	return &done, nil, nil
}
