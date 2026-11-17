// Package tts streams text to Cartesia over one WebSocket per session and
// returns raw PCM audio. Each assistant reply uses its own context, so a
// reply can be cancelled without dropping the connection.
package tts

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sync"

	"github.com/gorilla/websocket"
)

type Options struct {
	APIKey     string
	Version    string
	Model      string
	VoiceID    string
	SampleRate int
}

type Cartesia struct {
	opts Options
	conn *websocket.Conn
	wmu  sync.Mutex

	mu      sync.Mutex
	streams map[string]*Stream
	closed  bool
}

func Dial(ctx context.Context, opts Options) (*Cartesia, error) {
	q := url.Values{"cartesia_version": {opts.Version}}
	hdr := http.Header{"X-API-Key": {opts.APIKey}, "Cartesia-Version": {opts.Version}}
	conn, resp, err := websocket.DefaultDialer.DialContext(ctx, "wss://api.cartesia.ai/tts/websocket?"+q.Encode(), hdr)
	if err != nil {
		if resp != nil {
			return nil, fmt.Errorf("cartesia dial: %w (status %d)", err, resp.StatusCode)
		}
		return nil, fmt.Errorf("cartesia dial: %w", err)
	}
	c := &Cartesia{opts: opts, conn: conn, streams: map[string]*Stream{}}
	go c.readLoop()
	return c, nil
}

func (c *Cartesia) Close() {
	c.mu.Lock()
	c.closed = true
	for id, s := range c.streams {
		close(s.audio)
		delete(c.streams, id)
	}
	c.mu.Unlock()
	_ = c.conn.Close()
}

// Stream is one assistant reply: text goes in with Send, audio comes out of Audio.
type Stream struct {
	c     *Cartesia
	id    string
	audio chan []byte
}

func (c *Cartesia) NewStream() *Stream {
	s := &Stream{c: c, id: newID(), audio: make(chan []byte, 256)}
	c.mu.Lock()
	if c.closed {
		close(s.audio)
	} else {
		c.streams[s.id] = s
	}
	c.mu.Unlock()
	return s
}

// Audio yields PCM16 chunks and is closed when the reply's audio is finished.
func (s *Stream) Audio() <-chan []byte { return s.audio }

// Send adds text to the reply. Keep more=true until the final call.
func (s *Stream) Send(text string, more bool) error {
	return s.c.write(map[string]any{
		"model_id":   s.c.opts.Model,
		"transcript": text,
		"voice":      s.c.opts.VoiceID,
		"output_format": map[string]any{
			"container":   "raw",
			"encoding":    "pcm_s16le",
			"sample_rate": s.c.opts.SampleRate,
		},
		"language":   "en",
		"context_id": s.id,
		"continue":   more,
	})
}

// Finish tells Cartesia no more text is coming for this reply.
func (s *Stream) Finish() error { return s.Send("", false) }

// Cancel stops generation and closes Audio.
func (s *Stream) Cancel() {
	_ = s.c.write(map[string]any{"context_id": s.id, "cancel": true})
	s.c.finish(s.id)
}

func (c *Cartesia) write(v any) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.conn.WriteJSON(v)
}

func (c *Cartesia) finish(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s, ok := c.streams[id]; ok {
		close(s.audio)
		delete(c.streams, id)
	}
}

func (c *Cartesia) readLoop() {
	defer c.Close()
	for {
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		var msg struct {
			Type      string `json:"type"`
			ContextID string `json:"context_id"`
			Data      string `json:"data"`
			Done      bool   `json:"done"`
			Message   string `json:"message"`
		}
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		switch msg.Type {
		case "chunk":
			pcm, err := base64.StdEncoding.DecodeString(msg.Data)
			if err != nil {
				continue
			}
			c.mu.Lock()
			if s, ok := c.streams[msg.ContextID]; ok {
				select {
				case s.audio <- pcm:
				default:
					log.Printf("cartesia: audio buffer full, dropping chunk")
				}
			}
			c.mu.Unlock()
		case "error":
			log.Printf("cartesia error: %s", msg.Message)
			c.finish(msg.ContextID)
		}
		if msg.Done {
			c.finish(msg.ContextID)
		}
	}
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
