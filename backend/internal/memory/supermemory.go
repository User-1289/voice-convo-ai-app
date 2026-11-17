// Package memory is a small client for the Supermemory REST API.
// Each user gets their own namespace; Supermemory decides what's worth keeping.
package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"
)

const baseURL = "https://api.supermemory.ai"

type Client struct {
	key  string
	http *http.Client
}

func New(apiKey string) *Client {
	return &Client{key: apiKey, http: &http.Client{Timeout: 15 * time.Second}}
}

var unsafeChars = regexp.MustCompile(`[^a-zA-Z0-9_:-]`)

// Namespace maps a user ID to a valid Supermemory namespace.
func Namespace(userID string) string {
	ns := "user_" + unsafeChars.ReplaceAllString(userID, "_")
	if len(ns) > 100 {
		ns = ns[:100]
	}
	return ns
}

// Profile returns the long-lived and recent facts Supermemory has about the user.
func (c *Client) Profile(ctx context.Context, ns string) ([]string, error) {
	var out struct {
		Profile struct {
			Static  []struct{ Memory string } `json:"static"`
			Dynamic []struct{ Memory string } `json:"dynamic"`
		} `json:"profile"`
	}
	if err := c.post(ctx, "/ns/"+ns+"/profile", map[string]any{}, &out); err != nil {
		return nil, err
	}
	var facts []string
	for _, m := range out.Profile.Static {
		facts = append(facts, m.Memory)
	}
	for _, m := range out.Profile.Dynamic {
		facts = append(facts, m.Memory)
	}
	return facts, nil
}

// Search returns memories relevant to query. It uses hybrid mode so it also
// finds raw conversation chunks, which are searchable within seconds of being
// saved, while extracted memories can take longer to appear.
func (c *Client) Search(ctx context.Context, ns, query string, limit int) ([]string, error) {
	var out struct {
		Results []struct {
			Memory string `json:"memory"`
			Chunk  string `json:"chunk"`
		} `json:"results"`
	}
	body := map[string]any{"query": query, "searchMode": "hybrid", "limit": limit}
	if err := c.post(ctx, "/ns/"+ns+"/search", body, &out); err != nil {
		return nil, err
	}
	var facts []string
	for _, r := range out.Results {
		switch {
		case r.Memory != "":
			facts = append(facts, r.Memory)
		case r.Chunk != "":
			facts = append(facts, "From an earlier conversation: "+truncate(r.Chunk, 600))
		}
	}
	return facts, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// Add sends conversation text for Supermemory to learn from. Reusing docID
// appends to the same document, so one conversation stays one document.
func (c *Client) Add(ctx context.Context, ns, docID, content string) error {
	body := map[string]any{
		"content":  content,
		"id":       docID,
		"metadata": map[string]any{"source": "voice"},
		// Extract memories right away. The default ("dynamic") can leave the
		// profile empty for minutes, so the next conversation wouldn't know anything.
		"dreaming": "instant",
	}
	return c.post(ctx, "/ns/"+ns+"/document", body, nil)
}

func (c *Client) post(ctx context.Context, path string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("supermemory %s: %d %s", path, resp.StatusCode, msg)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
