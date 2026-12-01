// Package aiprovider calls the model provider an account declared: an endpoint that speaks
// the OpenAI chat completions API.
//
// It sends what it is handed and nothing else. What may be handed to it is decided by the
// callers, and for describing a transformer by the request message of that RPC, which
// carries no value of any database. The key is used here, in the API process, and never
// leaves it: no error, no log line and no response of this package spells it.
package aiprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/fishtre-compagnie/husonym/internal/safehttp"
)

// DefaultBaseURL is the API an empty base URL stands for.
const DefaultBaseURL = "https://api.openai.com/v1"

const (
	// completionTimeout bounds a completion: writing a transformer is one answer of a few
	// hundred tokens, and a user is waiting in front of a spinner.
	completionTimeout = 60 * time.Second
	// maxAnswerTokens bounds an answer: a transformer's JSON takes a few hundred tokens, and a
	// bound keeps a wandering model from spending the account's quota.
	maxAnswerTokens = 4096
	// probeTimeout bounds what a test of the setting does.
	probeTimeout = 15 * time.Second
	// maxResponseBytes bounds what is read of an answer: a model that does not stop, or an
	// endpoint that is not one, does not get to fill the memory of the API.
	maxResponseBytes = 2 << 20
)

// Provider is where to call, as whom, and which model.
type Provider struct {
	BaseURL string
	APIKey  string
	Model   string
}

// StatusError is an answer of the provider other than a success. It carries the status and
// the provider's own message, which says what is wrong (a model that does not exist, a key
// that is refused) without ever repeating the key.
type StatusError struct {
	StatusCode int
	Message    string
}

func (e *StatusError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("the AI provider answered %d", e.StatusCode)
	}
	return fmt.Sprintf("the AI provider answered %d: %s", e.StatusCode, e.Message)
}

// IsClientError tells whether the provider refused the request itself (4xx): retrying it
// unchanged gets the same answer.
func (e *StatusError) IsClientError() bool {
	return e.StatusCode >= 400 && e.StatusCode < 500
}

// ErrEmptyAnswer is returned when the provider answered without any content.
var ErrEmptyAnswer = errors.New("the AI provider answered with no content")

// Client calls providers. Its transport applies the deployment's policy, so that a base URL
// an account typed cannot make this deployment reach its own network.
type Client struct {
	http *http.Client
}

// New returns a client whose every request, redirects included, goes through the policy.
func New(policy safehttp.Policy) *Client {
	return NewWithHTTPClient(&http.Client{Transport: policy.Transport(completionTimeout, true)})
}

// NewWithHTTPClient returns a client over the given one: for tests, against a fake provider.
func NewWithHTTPClient(client *http.Client) *Client {
	return &Client{http: client}
}

// ResolveBaseURL is the base URL a provider is called at: the default when empty, and never
// with a trailing slash, so that the paths appended to it read the same either way.
func ResolveBaseURL(baseURL string) string {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return DefaultBaseURL
	}
	return strings.TrimRight(baseURL, "/")
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
	// MaxTokens bounds the answer; zero leaves it to the provider.
	MaxTokens int `json:"max_tokens,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

// Complete sends one user message and returns the text of the first answer. It does not
// retry: a refusal comes back the same, and a provider that is slow is not made slower.
func (c *Client) Complete(ctx context.Context, provider Provider, system, prompt string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, completionTimeout)
	defer cancel()

	messages := []chatMessage{}
	if system != "" {
		messages = append(messages, chatMessage{Role: "system", Content: system})
	}
	messages = append(messages, chatMessage{Role: "user", Content: prompt})
	body, err := json.Marshal(chatRequest{Model: provider.Model, Messages: messages, MaxTokens: maxAnswerTokens})
	if err != nil {
		return "", fmt.Errorf("unable to build the request to the AI provider: %w", err)
	}

	raw, err := c.do(ctx, provider, http.MethodPost, "/chat/completions", body)
	if err != nil {
		return "", err
	}
	var resp chatResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("the AI provider's answer is not a chat completion: %w", err)
	}
	if len(resp.Choices) == 0 || strings.TrimSpace(resp.Choices[0].Message.Content) == "" {
		return "", ErrEmptyAnswer
	}
	return resp.Choices[0].Message.Content, nil
}

// TryModel asks the model for a one-token answer. Listing the models proves the key, not
// that the key may run the model: a provider lists the models of every plan and refuses
// with 402 or 403 the ones the account's plan does not include. This is the one call that
// tells, for the price of a token.
func (c *Client) TryModel(ctx context.Context, provider Provider) error {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	body, err := json.Marshal(chatRequest{
		Model:     provider.Model,
		Messages:  []chatMessage{{Role: "user", Content: "Answer with the single word: ok"}},
		MaxTokens: 1,
	})
	if err != nil {
		return fmt.Errorf("unable to build the request to the AI provider: %w", err)
	}
	_, err = c.do(ctx, provider, http.MethodPost, "/chat/completions", body)
	return err
}

type modelsResponse struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
}

// ListModels returns the models the key may call. It costs nothing: no token is spent, which
// is why a test of the setting asks this rather than for a completion.
func (c *Client) ListModels(ctx context.Context, provider Provider) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	raw, err := c.do(ctx, provider, http.MethodGet, "/models", nil)
	if err != nil {
		return nil, err
	}
	var resp modelsResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("the AI provider's answer is not a list of models: %w", err)
	}
	models := make([]string, 0, len(resp.Data))
	for _, model := range resp.Data {
		models = append(models, model.ID)
	}
	return models, nil
}

func (c *Client) do(
	ctx context.Context,
	provider Provider,
	method, path string,
	body []byte,
) ([]byte, error) {
	endpoint, err := url.JoinPath(ResolveBaseURL(provider.BaseURL), path)
	if err != nil {
		return nil, fmt.Errorf("the base URL of the AI provider is not a URL: %w", err)
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, fmt.Errorf("unable to build the request to the AI provider: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+provider.APIKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	res, err := c.http.Do(req)
	if err != nil {
		// A url.Error names the URL, which is the base URL and a path: no secret in it.
		return nil, fmt.Errorf("unable to reach the AI provider: %w", err)
	}
	defer res.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("unable to read the AI provider's answer: %w", err)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, &StatusError{StatusCode: res.StatusCode, Message: errorMessage(raw, provider.APIKey)}
	}
	return raw, nil
}

// errorMessage reads the provider's own explanation of a refusal, in the shape OpenAI and
// the compatible servers give it, and makes sure it does not echo the key back: some
// providers quote the key they refused.
func errorMessage(raw []byte, apiKey string) string {
	var body struct {
		Error json.RawMessage `json:"error"`
		// Some compatible servers (Mistral among them) put the explanation at the top level.
		Message string          `json:"message"`
		Detail  json.RawMessage `json:"detail"`
	}
	message := ""
	if err := json.Unmarshal(raw, &body); err == nil && len(body.Error) == 0 {
		var detail string
		switch {
		case body.Message != "":
			message = body.Message
		case len(body.Detail) > 0 && json.Unmarshal(body.Detail, &detail) == nil:
			message = detail
		}
	}
	if err := json.Unmarshal(raw, &body); err == nil && len(body.Error) > 0 {
		var structured struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(body.Error, &structured); err == nil && structured.Message != "" {
			message = structured.Message
		} else {
			var plain string
			if err := json.Unmarshal(body.Error, &plain); err == nil {
				message = plain
			}
		}
	}
	if apiKey != "" {
		message = strings.ReplaceAll(message, apiKey, "***")
	}
	const maxMessage = 300
	if len(message) > maxMessage {
		message = message[:maxMessage] + "…"
	}
	return message
}
