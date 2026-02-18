package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const anthropicAPIURL = "https://api.anthropic.com/v1/messages"

type Claude struct {
	apiKey     string
	httpClient *http.Client
}

func NewClaude(apiKey string) *Claude {
	return &Claude{
		apiKey:     apiKey,
		httpClient: &http.Client{},
	}
}

// anthropic API types

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type tool struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

type request struct {
	Model     string    `json:"model"`
	MaxTokens int       `json:"max_tokens"`
	Messages  []message `json:"messages"`
	Tools     []tool    `json:"tools,omitempty"`
}

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

type response struct {
	Content []contentBlock `json:"content"`
	Error   *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (c *Claude) ProcessFocus(ctx context.Context, focusPrompt string, data string, model string) (string, error) {
	userContent := focusPrompt
	if data != "" {
		userContent = fmt.Sprintf("%s\n\n--- Collected Data ---\n%s", focusPrompt, data)
	}

	req := request{
		Model:     model,
		MaxTokens: 4096,
		Messages: []message{
			{Role: "user", Content: userContent},
		},
		Tools: []tool{
			{Type: "web_search_20250305", Name: "web_search"},
		},
	}

	return c.send(ctx, req)
}

func (c *Claude) SynthesizeReport(ctx context.Context, focusResponses []string, previousReports []string, synthesisPrompt string, model string) (string, error) {
	var sb strings.Builder
	sb.WriteString(synthesisPrompt)
	sb.WriteString("\n\n")

	if len(previousReports) > 0 {
		sb.WriteString("--- Previous Reports (for context continuity) ---\n")
		for i, r := range previousReports {
			fmt.Fprintf(&sb, "\n[Report %d]\n%s\n", i+1, r)
		}
		sb.WriteString("\n")
	}

	sb.WriteString(fmt.Sprintf("--- Current Report (%s) - Per-Topic Analyses ---\n", time.Now().Format("Mon Jan 2, 2006 3:04 PM")))
	for i, resp := range focusResponses {
		fmt.Fprintf(&sb, "\n[Topic %d]\n%s\n", i+1, resp)
	}

	req := request{
		Model:     model,
		MaxTokens: 8192,
		Messages: []message{
			{Role: "user", Content: sb.String()},
		},
	}

	return c.send(ctx, req)
}

func (c *Claude) send(ctx context.Context, reqBody request) (string, error) {
	body, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("marshaling request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", anthropicAPIURL, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("creating request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("sending request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("reading response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("API error (status %d): %s", resp.StatusCode, string(respBody))
	}

	var apiResp response
	if err := json.Unmarshal(respBody, &apiResp); err != nil {
		return "", fmt.Errorf("parsing response: %w", err)
	}

	if apiResp.Error != nil {
		return "", fmt.Errorf("API error: %s: %s", apiResp.Error.Type, apiResp.Error.Message)
	}

	// Extract text from content blocks
	var texts []string
	for _, block := range apiResp.Content {
		if block.Type == "text" && block.Text != "" {
			texts = append(texts, block.Text)
		}
	}

	if len(texts) == 0 {
		return "", fmt.Errorf("no text content in response")
	}

	return strings.Join(texts, "\n"), nil
}
