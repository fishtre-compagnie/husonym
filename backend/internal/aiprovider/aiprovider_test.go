package aiprovider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCompleteSendsThePromptToTheChatEndpointWithTheKey(t *testing.T) {
	var got chatRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/chat/completions", r.URL.Path)
		require.Equal(t, "Bearer sk-the-key", r.Header.Get("Authorization"))
		require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"the answer"}}]}`))
	}))
	defer server.Close()

	client := NewWithHTTPClient(server.Client())
	answer, err := client.Complete(context.Background(), Provider{
		BaseURL: server.URL + "/v1/",
		APIKey:  "sk-the-key",
		Model:   "a-model",
	}, "the system", "the prompt")
	require.NoError(t, err)
	require.Equal(t, "the answer", answer)
	require.Equal(t, "a-model", got.Model)
	require.Equal(t, []chatMessage{
		{Role: "system", Content: "the system"},
		{Role: "user", Content: "the prompt"},
	}, got.Messages)
}

func TestARefusalIsNotRetriedAndDoesNotRepeatTheKey(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"Incorrect API key provided: sk-the-key"}}`))
	}))
	defer server.Close()

	client := NewWithHTTPClient(server.Client())
	_, err := client.Complete(context.Background(), Provider{
		BaseURL: server.URL, APIKey: "sk-the-key", Model: "m",
	}, "", "p")

	var status *StatusError
	require.True(t, errors.As(err, &status))
	require.True(t, status.IsClientError())
	require.NotContains(t, err.Error(), "sk-the-key")
	require.Contains(t, err.Error(), "Incorrect API key provided")
	require.Equal(t, int32(1), calls.Load())
}

func TestAnEmptyAnswerIsAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[]}`))
	}))
	defer server.Close()

	_, err := NewWithHTTPClient(server.Client()).Complete(
		context.Background(), Provider{BaseURL: server.URL, APIKey: "k", Model: "m"}, "", "p",
	)
	require.ErrorIs(t, err, ErrEmptyAnswer)
}

func TestListModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/models", r.URL.Path)
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-4o-mini"},{"id":"gpt-4o"}]}`))
	}))
	defer server.Close()

	models, err := NewWithHTTPClient(server.Client()).ListModels(
		context.Background(), Provider{BaseURL: server.URL, APIKey: "k", Model: "m"},
	)
	require.NoError(t, err)
	require.Equal(t, []string{"gpt-4o-mini", "gpt-4o"}, models)
}

func TestResolveBaseURL(t *testing.T) {
	require.Equal(t, DefaultBaseURL, ResolveBaseURL(""))
	require.Equal(t, DefaultBaseURL, ResolveBaseURL("  "))
	require.Equal(t, "http://localhost:11434/v1", ResolveBaseURL("http://localhost:11434/v1/"))
}

func TestErrorMessageReadsTheTopLevelShapes(t *testing.T) {
	require.Equal(t, "not in your plan", errorMessage([]byte(`{"object":"error","message":"not in your plan"}`), ""))
	require.Equal(t, "payment required", errorMessage([]byte(`{"detail":"payment required"}`), ""))
	require.Equal(t, "bad key", errorMessage([]byte(`{"error":{"message":"bad key"}}`), ""))
	require.Equal(t, "key *** refused", errorMessage([]byte(`{"message":"key sk-secret refused"}`), "sk-secret"))
	require.Empty(t, errorMessage([]byte(`{"detail":[{"msg":"a list"}]}`), ""))
}
