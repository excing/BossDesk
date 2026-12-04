package infrastructure

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"bossdesk/internal/features/task/domain"
)

// OpenAIJevClient calls any OpenAI-compatible chat completions endpoint (including Jev / typesafe.ai).
type OpenAIJevClient struct {
	httpClient *http.Client
}

func NewOpenAIJevClient() *OpenAIJevClient {
	return NewOpenAIJevClientWithHTTP(&http.Client{Timeout: 20 * time.Second})
}

func NewOpenAIJevClientWithHTTP(client *http.Client) *OpenAIJevClient {
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	return &OpenAIJevClient{httpClient: client}
}

func (c *OpenAIJevClient) MatchAgent(
	ctx context.Context,
	baseURL, apiKey, model, taskTitle, taskDesc string,
	candidates []domain.JevCandidate,
) (string, string, error) {
	if strings.TrimSpace(baseURL) == "" || strings.TrimSpace(model) == "" {
		return "", "", fmt.Errorf("jev base_url or model is not configured")
	}
	if len(candidates) == 0 {
		return "", "", fmt.Errorf("no dispatchable candidate agents")
	}

	candidatesJSON, _ := json.Marshal(candidates)
	systemPrompt := `You are BossDesk's intelligent task dispatcher (Jev).
Given a task title, description, and a list of available agents with their roles and capabilities, select the single best matching agent_id.
Respond strictly in JSON format: {"agent_id": "<id or empty string if none matches>", "reason": "<short English explanation>"}.`

	userPrompt := fmt.Sprintf("Task Title: %s\n\nTask Description:\n%s\n\nAvailable Agents:\n%s",
		taskTitle, taskDesc, string(candidatesJSON))

	reqBody, _ := json.Marshal(map[string]any{
		"model": model,
		"temperature": 0.1,
		"response_format": map[string]string{
			"type": "json_object",
		},
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
	})

	endpoint := strings.TrimRight(baseURL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return "", "", fmt.Errorf("build jev request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(apiKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("call jev endpoint: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", "", fmt.Errorf("read jev response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("jev returned status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(bodyBytes, &completion); err != nil || len(completion.Choices) == 0 {
		return "", "", fmt.Errorf("unexpected jev completion response")
	}

	rawContent := strings.TrimSpace(completion.Choices[0].Message.Content)
	rawContent = strings.TrimPrefix(rawContent, "```json")
	rawContent = strings.TrimPrefix(rawContent, "```")
	rawContent = strings.TrimSuffix(rawContent, "```")
	rawContent = strings.TrimSpace(rawContent)

	var parsed struct {
		AgentID string `json:"agent_id"`
		Reason  string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(rawContent), &parsed); err != nil {
		return "", "", fmt.Errorf("parse jev decision json: %w", err)
	}
	return strings.TrimSpace(parsed.AgentID), strings.TrimSpace(parsed.Reason), nil
}
