package session

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yourname/backend/internal/agent"
	"github.com/yourname/backend/internal/protocol"
)

// turn is one assistant reply.
type turn struct {
	id            int
	fluxTurn      int    // Deepgram turn_index this reply answers
	transcript    string // what Deepgram heard in that turn
	prefixPending string // earlier words carried over from a cancelled reply
	userText      string // prefixPending + transcript
	note          string

	draft       bool // started on EagerEndOfTurn, waiting for EndOfTurn
	confirmed   chan struct{}
	confirmOnce sync.Once

	cancel context.CancelFunc
	result chan turnResult
}

type turnResult struct {
	turn         *turn
	res          agent.Result
	spoken       string
	audioStarted bool
	err          error
}

func (t *turn) confirm() { t.confirmOnce.Do(func() { close(t.confirmed) }) }

func (t *turn) isConfirmed() bool {
	select {
	case <-t.confirmed:
		return true
	default:
		return false
	}
}

func (t *turn) waitConfirmed(ctx context.Context) error {
	select {
	case <-t.confirmed:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// runTurn runs on its own goroutine and always sends exactly one result.
func (s *Session) runTurn(ctx context.Context, t *turn, history []agent.Message) {
	var (
		spoken       strings.Builder
		audioStarted atomic.Bool
		res          agent.Result
	)
	defer func() {
		err := res.Err
		if err == nil {
			err = ctx.Err()
		}
		t.result <- turnResult{turn: t, res: res, spoken: spoken.String(), audioStarted: audioStarted.Load(), err: err}
	}()

	// Build the user message: relevant memories, any note, then the words.
	userText := joinText(t.note, t.userText)
	if mem := s.recall(ctx, t.userText); mem != "" {
		userText = mem + "\n\n" + userText
	}

	// Audio pump: Cartesia -> client.
	stream := s.tts.NewStream()
	pumpDone := make(chan struct{})
	go func() {
		defer close(pumpDone)
		for pcm := range stream.Audio() {
			if ctx.Err() != nil {
				continue // drain; audio.clear has been sent
			}
			if !audioStarted.Swap(true) {
				s.sendEvent(protocol.Event{Type: protocol.AudioStart, TurnID: t.id})
			}
			s.sendAudio(pcm)
		}
		if ctx.Err() == nil && audioStarted.Load() {
			s.sendEvent(protocol.Event{Type: protocol.AudioEnd, TurnID: t.id})
		}
	}()

	var mu sync.Mutex // OnText and tool callbacks can run on different goroutines
	speak := func(sentence string) {
		sentence = strings.TrimSpace(sentence)
		if sentence == "" || t.waitConfirmed(ctx) != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if err := stream.Send(sentence+" ", true); err != nil {
			return
		}
		spoken.WriteString(sentence + " ")
		s.sendEvent(protocol.Event{Type: protocol.AssistantText, TurnID: t.id, Text: sentence})
	}

	var chunker sentenceChunker
	var filler sync.Once
	cb := agent.Callbacks{
		OnText: func(delta string) {
			for _, sentence := range chunker.Push(delta) {
				speak(sentence)
			}
		},
		WaitConfirmed: t.waitConfirmed,
		OnToolStart: func(name string) {
			s.sendEvent(protocol.Event{Type: protocol.ToolStarted, TurnID: t.id, Tool: name})
			filler.Do(func() { speak("One sec.") }) // avoid dead air while tools run
		},
		OnToolEnd: func(name string, isErr bool) {
			s.sendEvent(protocol.Event{Type: protocol.ToolFinished, TurnID: t.id, Tool: name, IsError: isErr})
		},
	}

	var toolExec agent.ToolExecutor
	if s.tools != nil {
		toolExec = s.tools
	}
	res = s.deps.Agent.Run(ctx, s.system, history, userText, toolExec, cb)
	speak(chunker.Flush())

	if ctx.Err() != nil {
		stream.Cancel()
		<-pumpDone
		return
	}
	_ = stream.Finish()
	select {
	case <-pumpDone:
	case <-ctx.Done():
		stream.Cancel()
		<-pumpDone
	case <-time.After(30 * time.Second):
		stream.Cancel()
		<-pumpDone
	}
}

// recall fetches memories relevant to what the user said. It's on the
// critical path, so it gives up after a short limit rather than delaying the reply.
func (s *Session) recall(ctx context.Context, query string) string {
	if s.deps.Memory == nil || query == "" {
		return ""
	}
	// Supermemory search usually takes 0.6-1.5s; a shorter limit means it never returns.
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	facts, err := s.deps.Memory.Search(ctx, s.ns, query, 5)
	if err != nil {
		log.Printf("session %s: memory search: %v", s.id, err)
		return ""
	}
	log.Printf("session %s: memory search found %d facts", s.id, len(facts))
	if len(facts) == 0 {
		return ""
	}
	return fmt.Sprintf("<memory>\n- %s\n</memory>", strings.Join(facts, "\n- "))
}

// sentenceChunker splits streamed text into sentences so speech can start
// before the whole reply is written.
type sentenceChunker struct{ buf strings.Builder }

func (c *sentenceChunker) Push(delta string) []string {
	c.buf.WriteString(delta)
	text := c.buf.String()
	var out []string
	start := 0
	for i := 0; i < len(text); i++ {
		ch := text[i]
		end := ch == '\n' ||
			((ch == '.' || ch == '!' || ch == '?') && i+1 < len(text) && (text[i+1] == ' ' || text[i+1] == '\n'))
		if end && i+1-start >= 8 {
			out = append(out, text[start:i+1])
			start = i + 1
		}
	}
	c.buf.Reset()
	c.buf.WriteString(text[start:])
	return out
}

func (c *sentenceChunker) Flush() string {
	s := c.buf.String()
	c.buf.Reset()
	return s
}
