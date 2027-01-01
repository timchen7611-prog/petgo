package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"wangmiao/pet-backend/internal/config"
)

// LLMMessage 通用对话消息结构
type LLMMessage struct {
	Role    string `json:"role"` // system | user | assistant
	Content string `json:"content"`
}

// ChatOptions 模型推理选项
type ChatOptions struct {
	Temperature float64
	MaxTokens   int
	JSONMode    bool
}

// LLMClient 统一多模型调用网关接口（支持 DeepSeek / OpenAI 兼容 / Gemini 原生 / Mock 兜底）
type LLMClient interface {
	Provider() string
	Model() string
	IsMock() bool
	Chat(ctx context.Context, messages []LLMMessage, opts ChatOptions) (string, error)
	ChatStream(ctx context.Context, messages []LLMMessage, opts ChatOptions, onDelta func(chunk string) error) (string, error)
}

// NewLLMClient 根据配置自动构造对应的模型客户端；未配置 API Key 时自动降级为确定性本地引擎
func NewLLMClient(cfg config.Config) LLMClient {
	timeout := time.Duration(cfg.AITimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	httpClient := &http.Client{Timeout: timeout}
	provider := strings.ToLower(strings.TrimSpace(cfg.AIProvider))
	apiKey := strings.TrimSpace(cfg.AIAPIKey)
	if apiKey == "" || provider == "" || provider == "mock" {
		return &MockClient{}
	}

	switch provider {
	case "deepseek":
		baseURL := strings.TrimRight(strings.TrimSpace(cfg.AIBaseURL), "/")
		if baseURL == "" {
			baseURL = "https://api.deepseek.com/v1"
		}
		model := strings.TrimSpace(cfg.AIModel)
		if model == "" {
			model = "deepseek-chat"
		}
		return &OpenAICompatClient{
			provider:   "deepseek",
			apiKey:     apiKey,
			baseURL:    baseURL,
			model:      model,
			httpClient: httpClient,
		}
	case "openai":
		baseURL := strings.TrimRight(strings.TrimSpace(cfg.AIBaseURL), "/")
		if baseURL == "" {
			baseURL = "https://api.openai.com/v1"
		}
		model := strings.TrimSpace(cfg.AIModel)
		if model == "" {
			model = "gpt-4o-mini"
		}
		return &OpenAICompatClient{
			provider:   "openai",
			apiKey:     apiKey,
			baseURL:    baseURL,
			model:      model,
			httpClient: httpClient,
		}
	default:
		// 默认按 Gemini 原生 REST 协议处理
		baseURL := strings.TrimRight(strings.TrimSpace(cfg.AIBaseURL), "/")
		if baseURL == "" {
			baseURL = "https://generativelanguage.googleapis.com/v1beta"
		}
		model := strings.TrimSpace(cfg.AIModel)
		if model == "" {
			model = "gemini-3.5-flash-lite"
		}
		return &GeminiClient{
			apiKey:     apiKey,
			baseURL:    baseURL,
			model:      model,
			httpClient: httpClient,
		}
	}
}

// ==================== Mock 兜底客户端 ====================

type MockClient struct{}

func (m *MockClient) Provider() string { return "mock" }
func (m *MockClient) Model() string    { return "petgo-rule-engine-v1" }
func (m *MockClient) IsMock() bool     { return true }

func (m *MockClient) Chat(_ context.Context, _ []LLMMessage, _ ChatOptions) (string, error) {
	return "", nil
}

func (m *MockClient) ChatStream(_ context.Context, _ []LLMMessage, _ ChatOptions, _ func(string) error) (string, error) {
	return "", nil
}

// ==================== DeepSeek / OpenAI 兼容协议客户端 ====================

type OpenAICompatClient struct {
	provider   string
	apiKey     string
	baseURL    string
	model      string
	httpClient *http.Client
}

func (c *OpenAICompatClient) Provider() string { return c.provider }
func (c *OpenAICompatClient) Model() string    { return c.model }
func (c *OpenAICompatClient) IsMock() bool     { return false }

type openAIChatRequest struct {
	Model          string           `json:"model"`
	Messages       []LLMMessage     `json:"messages"`
	Temperature    float64          `json:"temperature,omitempty"`
	MaxTokens      int              `json:"max_tokens,omitempty"`
	Stream         bool             `json:"stream,omitempty"`
	ResponseFormat *openAIRespFmt   `json:"response_format,omitempty"`
}

type openAIRespFmt struct {
	Type string `json:"type"`
}

type openAIChatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (c *OpenAICompatClient) Chat(ctx context.Context, messages []LLMMessage, opts ChatOptions) (string, error) {
	payload := openAIChatRequest{
		Model:       c.model,
		Messages:    messages,
		Temperature: opts.Temperature,
		MaxTokens:   opts.MaxTokens,
		Stream:      false,
	}
	if opts.JSONMode {
		payload.ResponseFormat = &openAIRespFmt{Type: "json_object"}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("%s API 错误(%d): %s", c.provider, resp.StatusCode, truncateRunes(string(body), 200))
	}
	var parsed openAIChatResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", err
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return "", fmt.Errorf("%s 返回错误: %s", c.provider, parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("%s 未返回有效内容", c.provider)
	}
	return strings.TrimSpace(parsed.Choices[0].Message.Content), nil
}

func (c *OpenAICompatClient) ChatStream(ctx context.Context, messages []LLMMessage, opts ChatOptions, onDelta func(chunk string) error) (string, error) {
	payload := openAIChatRequest{
		Model:       c.model,
		Messages:    messages,
		Temperature: opts.Temperature,
		MaxTokens:   opts.MaxTokens,
		Stream:      true,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Accept", "text/event-stream")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return "", fmt.Errorf("%s 流式 API 错误(%d): %s", c.provider, resp.StatusCode, truncateRunes(string(body), 200))
	}

	var full strings.Builder
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var chunk openAIChatResponse
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		piece := chunk.Choices[0].Delta.Content
		if piece == "" {
			continue
		}
		full.WriteString(piece)
		if onDelta != nil {
			if err := onDelta(piece); err != nil {
				return full.String(), err
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return full.String(), err
	}
	return strings.TrimSpace(full.String()), nil
}

// ==================== Gemini 原生 REST 客户端 ====================

type GeminiClient struct {
	apiKey     string
	baseURL    string
	model      string
	httpClient *http.Client
}

func (c *GeminiClient) Provider() string { return "gemini" }
func (c *GeminiClient) Model() string    { return c.model }
func (c *GeminiClient) IsMock() bool     { return false }

type geminiPart struct {
	Text string `json:"text"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiGenConfig struct {
	Temperature      float64 `json:"temperature,omitempty"`
	MaxOutputTokens  int     `json:"maxOutputTokens,omitempty"`
	ResponseMimeType string  `json:"responseMimeType,omitempty"`
}

type geminiRequest struct {
	SystemInstruction *geminiContent   `json:"systemInstruction,omitempty"`
	Contents          []geminiContent  `json:"contents"`
	GenerationConfig  *geminiGenConfig `json:"generationConfig,omitempty"`
}

type geminiResponse struct {
	Candidates []struct {
		Content geminiContent `json:"content"`
	} `json:"candidates"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (c *GeminiClient) buildRequest(messages []LLMMessage, opts ChatOptions) geminiRequest {
	var sysParts []geminiPart
	contents := make([]geminiContent, 0, len(messages))
	for _, msg := range messages {
		switch msg.Role {
		case "system":
			sysParts = append(sysParts, geminiPart{Text: msg.Content})
		case "assistant":
			contents = append(contents, geminiContent{
				Role:  "model",
				Parts: []geminiPart{{Text: msg.Content}},
			})
		default:
			contents = append(contents, geminiContent{
				Role:  "user",
				Parts: []geminiPart{{Text: msg.Content}},
			})
		}
	}
	req := geminiRequest{Contents: contents}
	if len(sysParts) > 0 {
		req.SystemInstruction = &geminiContent{Parts: sysParts}
	}
	cfg := &geminiGenConfig{
		Temperature:     opts.Temperature,
		MaxOutputTokens: opts.MaxTokens,
	}
	if opts.JSONMode {
		cfg.ResponseMimeType = "application/json"
	}
	req.GenerationConfig = cfg
	return req
}

func (c *GeminiClient) Chat(ctx context.Context, messages []LLMMessage, opts ChatOptions) (string, error) {
	payload := c.buildRequest(messages, opts)
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	endpoint := fmt.Sprintf("%s/models/%s:generateContent?key=%s", c.baseURL, c.model, c.apiKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("gemini API 错误(%d): %s", resp.StatusCode, truncateRunes(string(body), 200))
	}
	var parsed geminiResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", err
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return "", fmt.Errorf("gemini 返回错误: %s", parsed.Error.Message)
	}
	text := extractGeminiText(parsed)
	if text == "" {
		return "", fmt.Errorf("gemini 未返回有效内容")
	}
	return text, nil
}

func (c *GeminiClient) ChatStream(ctx context.Context, messages []LLMMessage, opts ChatOptions, onDelta func(chunk string) error) (string, error) {
	payload := c.buildRequest(messages, opts)
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	endpoint := fmt.Sprintf("%s/models/%s:streamGenerateContent?alt=sse&key=%s", c.baseURL, c.model, c.apiKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return "", fmt.Errorf("gemini 流式 API 错误(%d): %s", resp.StatusCode, truncateRunes(string(body), 200))
	}

	var full strings.Builder
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		var chunk geminiResponse
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		piece := extractGeminiText(chunk)
		if piece == "" {
			continue
		}
		full.WriteString(piece)
		if onDelta != nil {
			if err := onDelta(piece); err != nil {
				return full.String(), err
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return full.String(), err
	}
	return strings.TrimSpace(full.String()), nil
}

func extractGeminiText(resp geminiResponse) string {
	if len(resp.Candidates) == 0 {
		return ""
	}
	var b strings.Builder
	for _, part := range resp.Candidates[0].Content.Parts {
		b.WriteString(part.Text)
	}
	return b.String()
}
