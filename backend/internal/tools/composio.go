// Package tools connects to a per-user Composio Tool Router session over MCP
// and exposes its tools to the agent.
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/shared"
)

const sessionURL = "https://backend.composio.dev/api/v3/tool_router/session"

type Composio struct {
	session *mcp.ClientSession
	tools   []openai.ChatCompletionToolUnionParam
}

// Connect creates (or reuses) the user's Tool Router session and opens its MCP endpoint.
func Connect(ctx context.Context, apiKey, userID string, toolkits []string) (*Composio, error) {
	body := map[string]any{"user_id": userID}
	if len(toolkits) > 0 {
		body["toolkits"] = map[string]any{"enable": toolkits}
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sessionURL, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("composio session: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("composio session: %d %s", resp.StatusCode, msg)
	}
	var sess struct {
		SessionID string `json:"session_id"`
		MCP       struct {
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		} `json:"mcp"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&sess); err != nil {
		return nil, fmt.Errorf("composio session decode: %w", err)
	}

	headers := map[string]string{"x-api-key": apiKey}
	for k, v := range sess.MCP.Headers {
		headers[k] = v
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "voice-ai", Version: "0.1.0"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             sess.MCP.URL,
		HTTPClient:           &http.Client{Transport: headerTransport{headers}, Timeout: 60 * time.Second},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("composio mcp connect: %w", err)
	}

	c := &Composio{session: cs}
	for t, err := range cs.Tools(ctx, nil) {
		if err != nil {
			cs.Close()
			return nil, fmt.Errorf("composio list tools: %w", err)
		}
		c.tools = append(c.tools, toOpenAITool(t))
	}
	return c, nil
}

func (c *Composio) Tools() []openai.ChatCompletionToolUnionParam { return c.tools }

// Call runs a tool. isError means the tool ran but reported a failure, which
// is passed back to the model rather than treated as a Go error.
func (c *Composio) Call(ctx context.Context, name, input string) (text string, isError bool, err error) {
	var args map[string]any
	if input != "" {
		if err := json.Unmarshal([]byte(input), &args); err != nil {
			return "invalid tool input: " + err.Error(), true, nil
		}
	}
	res, err := c.session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return "", true, err
	}
	var sb strings.Builder
	for _, content := range res.Content {
		if t, ok := content.(*mcp.TextContent); ok {
			sb.WriteString(t.Text)
			sb.WriteString("\n")
		}
	}
	if sb.Len() == 0 && res.StructuredContent != nil {
		b, _ := json.Marshal(res.StructuredContent)
		sb.Write(b)
	}
	return strings.TrimSpace(sb.String()), res.IsError, nil
}

func (c *Composio) Close() { _ = c.session.Close() }

func toOpenAITool(t *mcp.Tool) openai.ChatCompletionToolUnionParam {
	params, _ := t.InputSchema.(map[string]any)
	if params == nil {
		params = map[string]any{"type": "object", "properties": map[string]any{}}
	}
	return openai.ChatCompletionToolUnionParam{OfFunction: &openai.ChatCompletionFunctionToolParam{
		Function: shared.FunctionDefinitionParam{
			Name:        t.Name,
			Description: openai.String(t.Description),
			Parameters:  shared.FunctionParameters(params),
		},
	}}
}

type headerTransport struct{ headers map[string]string }

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range h.headers {
		r.Header.Set(k, v)
	}
	return http.DefaultTransport.RoundTrip(r)
}
