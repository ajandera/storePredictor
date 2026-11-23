package assistant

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

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultOllamaHost  = "http://localhost:11434"
	defaultOllamaModel = "qwen2.5:7b"
	maxToolRounds      = 6
	maxToolResultBytes = 12000
)

const systemPrompt = `You are the assistant of the storePredictor e-commerce analytics app.
Answer questions about the user's stores ONLY with data returned by the provided tools. Never invent numbers.
Never ask the user for a store id: the accessible stores are listed below. If there is exactly one store use it; if there are several and the question does not name one, ask which store (by url).
Always call a tool to get figures instead of asking for permission. Reply in the language of the question, briefly, and mention currency and period when you quote figures.`

// Config of the Ollama connection, read from OLLAMA_HOST and OLLAMA_MODEL.
type Config struct {
	Host  string
	Model string
}

// ConfigFromEnv returns the Ollama configuration with defaults for a local install.
func ConfigFromEnv() Config {
	c := Config{Host: os.Getenv("OLLAMA_HOST"), Model: os.Getenv("OLLAMA_MODEL")}
	if c.Host == "" {
		c.Host = defaultOllamaHost
	}
	if !strings.HasPrefix(c.Host, "http") {
		c.Host = "http://" + c.Host
	}
	if c.Model == "" {
		c.Model = defaultOllamaModel
	}
	return c
}

type message struct {
	Role      string     `json:"role"`
	Content   string     `json:"content"`
	ToolCalls []toolCall `json:"tool_calls,omitempty"`
}

type toolCall struct {
	Function struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	} `json:"function"`
}

type chatRequest struct {
	Model    string         `json:"model"`
	Messages []message      `json:"messages"`
	Tools    []ollamaTool   `json:"tools,omitempty"`
	Stream   bool           `json:"stream"`
	Options  map[string]any `json:"options,omitempty"`
}

type ollamaTool struct {
	Type     string         `json:"type"`
	Function ollamaFunction `json:"function"`
}

type ollamaFunction struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Parameters  any    `json:"parameters"`
}

type chatResponse struct {
	Message message `json:"message"`
	Error   string  `json:"error"`
}

var httpClient = &http.Client{Timeout: 3 * time.Minute}

// Ask connects to the MCP server through an in-memory transport and lets the
// model call its tools until it produces the final answer.
func Ask(ctx context.Context, cfg Config, server *mcp.Server, question string) (string, error) {
	clientT, serverT := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, serverT, nil)
	if err != nil {
		return "", err
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "storepredictor-chat", Version: "1.0.0"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		return "", err
	}
	defer cs.Close()

	listed, err := cs.ListTools(ctx, nil)
	if err != nil {
		return "", err
	}
	var tools []ollamaTool
	for _, t := range listed.Tools {
		tools = append(tools, ollamaTool{Type: "function", Function: ollamaFunction{Name: t.Name, Description: t.Description, Parameters: t.InputSchema}})
	}

	// small models often skip list_stores, so the accessible stores are given up front
	stores := runTool(ctx, cs, toolCall{Function: struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}{Name: "list_stores", Arguments: map[string]any{}}})
	messages := []message{
		{Role: "system", Content: systemPrompt + "\n\nAccessible stores (list_stores result): " + stores},
		{Role: "user", Content: question},
	}
	for round := 0; round < maxToolRounds; round++ {
		reply, err := chat(ctx, cfg, messages, tools)
		if err != nil {
			return "", err
		}
		messages = append(messages, reply)
		if len(reply.ToolCalls) == 0 {
			return strings.TrimSpace(reply.Content), nil
		}
		for _, call := range reply.ToolCalls {
			messages = append(messages, message{Role: "tool", Content: runTool(ctx, cs, call)})
		}
	}
	return "", fmt.Errorf("model did not finish within %d tool rounds", maxToolRounds)
}

// runTool executes a tool call; errors are returned to the model as text so it can recover.
func runTool(ctx context.Context, cs *mcp.ClientSession, call toolCall) string {
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: call.Function.Name, Arguments: call.Function.Arguments})
	if err != nil {
		return "error: " + err.Error()
	}
	var sb strings.Builder
	for _, c := range res.Content {
		if text, ok := c.(*mcp.TextContent); ok {
			sb.WriteString(text.Text)
		}
	}
	out := sb.String()
	if res.IsError {
		out = "error: " + out
	}
	if len(out) > maxToolResultBytes {
		out = out[:maxToolResultBytes] + "... (truncated)"
	}
	return out
}

func chat(ctx context.Context, cfg Config, messages []message, tools []ollamaTool) (message, error) {
	body, err := json.Marshal(chatRequest{Model: cfg.Model, Messages: messages, Tools: tools, Stream: false,
		Options: map[string]any{"temperature": 0.1}})
	if err != nil {
		return message{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(cfg.Host, "/")+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return message{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return message{}, fmt.Errorf("ollama unreachable: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return message{}, err
	}
	var out chatResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return message{}, fmt.Errorf("ollama bad response (%d)", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK || out.Error != "" {
		return message{}, fmt.Errorf("ollama error (%d): %s", resp.StatusCode, out.Error)
	}
	return out.Message, nil
}
