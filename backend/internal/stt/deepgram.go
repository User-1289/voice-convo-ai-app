// Package stt streams audio to Deepgram Flux and reports turn events.
package stt

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"sync"

	"github.com/gorilla/websocket"
)

// Flux event names (TurnInfo.event).
const (
	StartOfTurn    = "StartOfTurn"
	Update         = "Update"
	EagerEndOfTurn = "EagerEndOfTurn" // only sent when eager_eot_threshold is set
	TurnResumed    = "TurnResumed"    // only sent when eager_eot_threshold is set
	EndOfTurn      = "EndOfTurn"
)

type TurnEvent struct {
	Event      string `json:"event"`
	TurnIndex  int    `json:"turn_index"`
	Transcript string `json:"transcript"`
}

type Flux struct {
	conn   *websocket.Conn
	wmu    sync.Mutex // gorilla allows one concurrent writer
	events chan TurnEvent
	once   sync.Once
}

// Dial opens a Flux stream for raw linear16 mono audio.
func Dial(ctx context.Context, apiKey string, sampleRate int, eagerEOT string) (*Flux, error) {
	q := url.Values{
		"model":       {"flux-general-en"},
		"encoding":    {"linear16"},
		"sample_rate": {strconv.Itoa(sampleRate)},
	}
	if eagerEOT != "" {
		q.Set("eager_eot_threshold", eagerEOT)
	}
	hdr := http.Header{"Authorization": {"Token " + apiKey}}
	conn, resp, err := websocket.DefaultDialer.DialContext(ctx, "wss://api.deepgram.com/v2/listen?"+q.Encode(), hdr)
	if err != nil {
		if resp != nil {
			return nil, fmt.Errorf("deepgram dial: %w (status %d)", err, resp.StatusCode)
		}
		return nil, fmt.Errorf("deepgram dial: %w", err)
	}
	f := &Flux{conn: conn, events: make(chan TurnEvent, 64)}
	go f.readLoop()
	return f, nil
}

// Events is closed when the Deepgram connection ends.
func (f *Flux) Events() <-chan TurnEvent { return f.events }

func (f *Flux) SendAudio(pcm []byte) error {
	f.wmu.Lock()
	defer f.wmu.Unlock()
	return f.conn.WriteMessage(websocket.BinaryMessage, pcm)
}

func (f *Flux) Close() {
	f.once.Do(func() {
		f.wmu.Lock()
		_ = f.conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"CloseStream"}`))
		f.wmu.Unlock()
		_ = f.conn.Close()
	})
}

func (f *Flux) readLoop() {
	defer close(f.events)
	for {
		_, data, err := f.conn.ReadMessage()
		if err != nil {
			return
		}
		var msg struct {
			Type        string `json:"type"`
			Description string `json:"description"`
			TurnEvent
		}
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		switch msg.Type {
		case "TurnInfo":
			f.events <- msg.TurnEvent
		case "Error":
			log.Printf("deepgram error: %s", data)
		}
	}
}
