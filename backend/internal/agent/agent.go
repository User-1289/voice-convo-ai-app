// Package agent runs one assistant reply: it streams the model's response,
// runs any tool calls, and loops until the model produces a final answer.
package agent

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/shared"
)

const maxToolRounds = 8

// Message is one entry in the conversation history.
type Message = openai.ChatCompletionMessageParamUnion

type ToolExecutor interface {
	Tools() []openai.ChatCompletionToolUnionParam
	// Call runs a tool. args is the raw JSON the model produced.
	Call(ctx context.Context, name, args string) (text string, isError bool, err error)
}

type Agent struct {
	client openai.Client
	model  string
	effort string // reasoning effort; empty for non-reasoning models
}

// New reads OPENAI_API_KEY from the environment.
func New(model, reasoningEffort string) *Agent {
	return &Agent{client: openai.NewClient(), model: model, effort: reasoningEffort}
}

type Callbacks struct {
	// OnText receives streamed reply text as it arrives.
	OnText func(delta string)
	// WaitConfirmed blocks until the turn is confirmed (used for speculative
	// replies). Tools never run before it returns nil.
	WaitConfirmed func(ctx context.Context) error
	OnToolStart   func(name string)
	OnToolEnd     func(name string, isError bool)
}

type Result struct {
	// Messages starts with the user message, then every completed tool round,
	// then the final assistant message if Completed.
	Messages   []Message
	ToolRounds int
	Completed  bool
	Err        error
}

// Run streams one reply. tools may be nil.
func (a *Agent) Run(ctx context.Context, system string, history []Message, userText string, tools ToolExecutor, cb Callbacks) Result {
	user := openai.UserMessage(userText)
	msgs := make([]Message, 0, len(history)+2)
	msgs = append(msgs, openai.SystemMessage(system))
	msgs = append(msgs, history...)
	msgs = append(msgs, user)
	res := Result{Messages: []Message{user}}

	var toolDefs []openai.ChatCompletionToolUnionParam
	if tools != nil {
		toolDefs = tools.Tools()
	}

	for round := 0; round <= maxToolRounds; round++ {
		params := openai.ChatCompletionNewParams{
			Model:    shared.ChatModel(a.model),
			Messages: msgs,
		}
		if round < maxToolRounds { // on the last round, force a spoken answer
			params.Tools = toolDefs
		}
		if a.effort != "" {
			params.ReasoningEffort = shared.ReasoningEffort(a.effort)
		}

		stream := a.client.Chat.Completions.NewStreaming(ctx, params)
		acc := openai.ChatCompletionAccumulator{}
		for stream.Next() {
			chunk := stream.Current()
			acc.AddChunk(chunk)
			if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" && cb.OnText != nil {
				cb.OnText(chunk.Choices[0].Delta.Content)
			}
		}
		err := stream.Err()
		_ = stream.Close()
		if err != nil {
			res.Err = err
			return res
		}
		if len(acc.Choices) == 0 {
			res.Err = errors.New("model returned no choices")
			return res
		}

		choice := acc.Choices[0]
		assistant := choice.Message.ToParam()
		msgs = append(msgs, assistant)

		if len(choice.Message.ToolCalls) == 0 {
			res.Messages = append(res.Messages, assistant)
			res.Completed = true
			return res
		}

		if err := cb.WaitConfirmed(ctx); err != nil {
			res.Err = err
			return res
		}

		results := a.runTools(ctx, choice.Message.ToolCalls, tools, cb)
		msgs = append(msgs, results...)
		res.Messages = append(res.Messages, assistant)
		res.Messages = append(res.Messages, results...)
		res.ToolRounds++

		if err := ctx.Err(); err != nil {
			res.Err = err
			return res
		}
	}
	res.Err = errors.New("too many tool rounds")
	return res
}

// runTools executes every tool call concurrently. Calls use a context that is
// not cancelled by an interruption: once an action has started (e.g. sending
// an email) it finishes, and its result is kept in history so the model knows
// it happened.
func (a *Agent) runTools(ctx context.Context, calls []openai.ChatCompletionMessageToolCallUnion, tools ToolExecutor, cb Callbacks) []Message {
	toolCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
	defer cancel()

	results := make([]Message, len(calls))
	var wg sync.WaitGroup
	for i, call := range calls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			name := call.Function.Name
			if cb.OnToolStart != nil {
				cb.OnToolStart(name)
			}
			text, isErr := "no tools are connected", true
			if tools != nil {
				var err error
				text, isErr, err = tools.Call(toolCtx, name, call.Function.Arguments)
				if err != nil {
					text, isErr = "tool error: "+err.Error(), true
				}
			}
			if text == "" {
				text = "(no output)"
			}
			if isErr {
				text = "ERROR: " + text
			}
			if cb.OnToolEnd != nil {
				cb.OnToolEnd(name, isErr)
			}
			results[i] = openai.ToolMessage(text, call.ID)
		}()
	}
	wg.Wait()
	return results
}
