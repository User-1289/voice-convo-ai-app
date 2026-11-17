// Package session runs one voice conversation over one client WebSocket.
//
// Goroutines per session:
//   - reader:  client audio -> Deepgram (never blocks on anything else)
//   - writer:  the only goroutine that writes to the client socket
//   - manager: Run's select loop; the only goroutine that touches turn state
//   - turn:    one per assistant reply (Claude + tools + TTS), cancellable
//
// Memory writes go to a shared background worker pool.
package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/yourname/backend/internal/agent"
	"github.com/yourname/backend/internal/config"
	"github.com/yourname/backend/internal/memory"
	"github.com/yourname/backend/internal/protocol"
	"github.com/yourname/backend/internal/stt"
	"github.com/yourname/backend/internal/tools"
	"github.com/yourname/backend/internal/tts"
	"github.com/yourname/backend/internal/worker"
)

type Deps struct {
	Cfg    config.Config
	Agent  *agent.Agent
	Memory *memory.Client // nil when memory is disabled
	Pool   *worker.Pool
}

type Session struct {
	id     string
	userID string
	ns     string
	conn   *websocket.Conn
	deps   Deps

	ctx    context.Context
	cancel context.CancelFunc
	out    chan outFrame
	// control carries client requests (e.g. interrupt) to the manager goroutine.
	control chan string

	stt    *stt.Flux
	tts    *tts.Cartesia
	tools  *tools.Composio // nil when tools are disabled or failed to connect
	system string

	// Turn state. Only the manager goroutine (Run) reads or writes these.
	history  []agent.Message
	pending  string // user words from a reply that was cancelled before reaching them
	note     string // context for the next user message, e.g. "you were interrupted"
	active   *turn
	nextTurn int
}

type outFrame struct {
	msgType int
	data    []byte
}

func New(conn *websocket.Conn, userID, sessionID string, deps Deps) *Session {
	return &Session{
		id:      sessionID,
		userID:  userID,
		ns:      memory.Namespace(userID),
		conn:    conn,
		deps:    deps,
		out:     make(chan outFrame, 512),
		control: make(chan string, 4),
	}
}

// Run blocks until the conversation ends.
func (s *Session) Run(parent context.Context) {
	s.ctx, s.cancel = context.WithCancel(parent)
	defer s.cancel()

	go s.writeLoop()
	defer s.conn.Close()

	if err := s.setup(); err != nil {
		log.Printf("session %s setup: %v", s.id, err)
		s.sendEvent(protocol.Event{Type: protocol.Error, Message: "couldn't start the conversation: " + err.Error()})
		time.Sleep(200 * time.Millisecond) // let the writer flush the error
		return
	}
	defer s.stt.Close()
	defer s.tts.Close()
	if s.tools != nil {
		defer s.tools.Close()
	}

	go s.readLoop()
	s.sendEvent(protocol.Event{Type: protocol.SessionReady, SampleRate: protocol.OutputSampleRate})
	log.Printf("session %s started (user %s, tools=%v, memory=%v)", s.id, s.userID, s.tools != nil, s.deps.Memory != nil)

	for {
		var results <-chan turnResult
		if s.active != nil {
			results = s.active.result
		}
		select {
		case <-s.ctx.Done():
			if s.active != nil {
				s.cancelTurn(false)
			}
			log.Printf("session %s ended", s.id)
			return
		case ev, ok := <-s.stt.Events():
			if !ok {
				log.Printf("session %s: deepgram connection closed", s.id)
				return
			}
			s.handleSTT(ev)
		case r := <-results:
			s.applyResult(r, false)
		case msg := <-s.control:
			if msg == protocol.Interrupt && s.active != nil {
				s.cancelTurn(true)
			}
		}
	}
}

// setup connects to every service in parallel. Deepgram and Cartesia are
// required; tools and memory are optional and only logged on failure.
func (s *Session) setup() error {
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	cfg := s.deps.Cfg

	var (
		wg             sync.WaitGroup
		sttErr, ttsErr error
		profile        []string
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		s.stt, sttErr = stt.Dial(ctx, cfg.DeepgramKey, protocol.InputSampleRate, cfg.DeepgramEagerEOT)
	}()
	go func() {
		defer wg.Done()
		s.tts, ttsErr = tts.Dial(ctx, tts.Options{
			APIKey: cfg.CartesiaKey, Version: cfg.CartesiaVersion, Model: cfg.CartesiaModel,
			VoiceID: cfg.CartesiaVoiceID, SampleRate: protocol.OutputSampleRate,
		})
	}()
	if cfg.ComposioKey != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := tools.Connect(ctx, cfg.ComposioKey, s.userID, cfg.ComposioToolkits)
			if err != nil {
				log.Printf("session %s: tools disabled: %v", s.id, err)
				return
			}
			s.tools = c
		}()
	}
	if s.deps.Memory != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, err := s.deps.Memory.Profile(ctx, s.ns)
			if err != nil {
				log.Printf("session %s: memory profile: %v", s.id, err)
				return
			}
			log.Printf("session %s: memory profile has %d facts", s.id, len(p))
			profile = p
		}()
	}
	wg.Wait()

	if err := errors.Join(sttErr, ttsErr); err != nil {
		if s.stt != nil {
			s.stt.Close()
		}
		if s.tts != nil {
			s.tts.Close()
		}
		if s.tools != nil {
			s.tools.Close()
		}
		return err
	}
	s.system = buildSystem(profile)
	return nil
}

// handleSTT is the turn-taking logic. See the README for the rules.
func (s *Session) handleSTT(ev stt.TurnEvent) {
	text := strings.TrimSpace(ev.Transcript)

	switch ev.Event {
	case stt.StartOfTurn, stt.Update:
		if text == "" {
			return
		}
		s.sendEvent(protocol.Event{Type: protocol.TranscriptPartial, Text: text})
		// The user is saying real words in a new turn while a reply from an
		// earlier turn is still running: stop it.
		if s.active != nil && s.active.fluxTurn != ev.TurnIndex {
			s.cancelTurn(true)
		}

	case stt.EagerEndOfTurn:
		// Flux thinks the user is probably done. Start a reply now, but hold
		// speech and tools until EndOfTurn confirms it.
		if s.active == nil && text != "" {
			s.startTurn(text, ev.TurnIndex, true)
		}

	case stt.TurnResumed:
		// The user kept talking. Flux keeps it as the same turn, so just drop the draft.
		if s.active != nil && s.active.draft && !s.active.isConfirmed() {
			s.cancelTurn(false)
		}

	case stt.EndOfTurn:
		if text != "" {
			s.sendEvent(protocol.Event{Type: protocol.TranscriptFinal, Text: text})
		}
		if a := s.active; a != nil && a.draft && a.fluxTurn == ev.TurnIndex && a.transcript == text {
			a.confirm() // the draft matches what the user said: let it speak
			return
		}
		if s.active != nil {
			// A reply to an earlier turn may still be playing; clear it.
			s.cancelTurn(s.active.fluxTurn != ev.TurnIndex)
		}
		if text != "" || s.pending != "" {
			s.startTurn(text, ev.TurnIndex, false)
		}
	}
}

func (s *Session) startTurn(transcript string, fluxTurn int, draft bool) {
	s.nextTurn++
	t := &turn{
		id:            s.nextTurn,
		fluxTurn:      fluxTurn,
		transcript:    transcript,
		prefixPending: s.pending,
		userText:      joinText(s.pending, transcript),
		note:          s.note,
		draft:         draft,
		confirmed:     make(chan struct{}),
		result:        make(chan turnResult, 1),
	}
	s.pending, s.note = "", ""
	if !draft {
		t.confirm()
	}

	history := append([]agent.Message(nil), s.history...) // the turn gets its own copy

	ctx, cancel := context.WithCancel(s.ctx)
	t.cancel = cancel
	s.active = t
	go s.runTurn(ctx, t, history)
}

// cancelTurn stops the active reply and waits for it to report what it got
// through, so history stays consistent before the next reply starts.
func (s *Session) cancelTurn(interrupted bool) {
	t := s.active
	if t == nil {
		return
	}
	t.cancel()
	if interrupted {
		s.sendEvent(protocol.Event{Type: protocol.AudioClear, TurnID: t.id})
	}
	select {
	case r := <-t.result:
		s.applyResult(r, interrupted)
	case <-time.After(5 * time.Second):
		log.Printf("session %s: turn %d did not stop in time", s.id, t.id)
		s.active = nil
	}
}

// applyResult commits what a finished or cancelled reply got through.
func (s *Session) applyResult(r turnResult, interrupted bool) {
	t := r.turn
	t.cancel() // release the turn's context
	s.active = nil

	if r.err != nil && !errors.Is(r.err, context.Canceled) {
		log.Printf("session %s turn %d: %v", s.id, t.id, r.err)
		s.sendEvent(protocol.Event{Type: protocol.Error, TurnID: t.id, Message: "the assistant hit an error"})
	}

	reachedUser := t.isConfirmed() && (r.res.Completed || r.res.ToolRounds > 0 || r.audioStarted)
	if !reachedUser {
		// Nothing was said or done, so keep the user's words for the next reply.
		if t.draft {
			s.pending = t.prefixPending // Flux will send this turn's words again in EndOfTurn
		} else {
			s.pending = t.userText
		}
		s.note = t.note
		return
	}

	s.history = append(s.history, r.res.Messages...)

	if interrupted && r.audioStarted {
		s.note = fmt.Sprintf("(You were interrupted. The user heard roughly this much of your reply: %q)", r.spoken)
	}
	if !interrupted && r.res.Completed {
		s.sendEvent(protocol.Event{Type: protocol.AssistantDone, TurnID: t.id})
	}
	s.saveMemory(t.userText, r.spoken)
}

func (s *Session) saveMemory(userText, assistantText string) {
	if s.deps.Memory == nil || strings.TrimSpace(userText) == "" {
		return
	}
	mem, ns, doc := s.deps.Memory, s.ns, s.id
	content := fmt.Sprintf("User: %s\nAssistant: %s\n", userText, assistantText)
	s.deps.Pool.Submit("memory.add", func(ctx context.Context) error {
		if err := mem.Add(ctx, ns, doc, content); err != nil {
			return err
		}
		log.Printf("memory saved (namespace %s)", ns)
		return nil
	})
}

// readLoop forwards client audio to Deepgram. Any read error ends the session.
func (s *Session) readLoop() {
	defer s.cancel()
	for {
		msgType, data, err := s.conn.ReadMessage()
		if err != nil {
			return
		}
		switch msgType {
		case websocket.BinaryMessage:
			if err := s.stt.SendAudio(data); err != nil {
				log.Printf("session %s: send audio: %v", s.id, err)
				return
			}
		case websocket.TextMessage:
			var ev protocol.Event
			if json.Unmarshal(data, &ev) != nil {
				continue
			}
			switch ev.Type {
			case protocol.SessionEnd:
				return
			case protocol.Interrupt:
				select {
				case s.control <- ev.Type:
				default:
				}
			}
		}
	}
}

// writeLoop is the only goroutine that writes to the client socket.
func (s *Session) writeLoop() {
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case f := <-s.out:
			_ = s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := s.conn.WriteMessage(f.msgType, f.data); err != nil {
				s.cancel()
				return
			}
		case <-ping.C:
			_ = s.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second))
		case <-s.ctx.Done():
			return
		}
	}
}

func (s *Session) sendEvent(ev protocol.Event) {
	b, _ := json.Marshal(ev)
	s.enqueue(outFrame{websocket.TextMessage, b})
}

func (s *Session) sendAudio(pcm []byte) {
	s.enqueue(outFrame{websocket.BinaryMessage, pcm})
}

func (s *Session) enqueue(f outFrame) {
	select {
	case s.out <- f:
	case <-s.ctx.Done():
	}
}

func joinText(a, b string) string {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + " " + b
}
