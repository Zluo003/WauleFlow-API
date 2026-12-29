package websearch

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type deepseekRoundTripFunc func(*http.Request) (*http.Response, error)

func (f deepseekRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func deepseekTestClient(status int, body string, seen *http.Request, seenBody *[]byte) *http.Client {
	return &http.Client{Transport: deepseekRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		*seen = *r
		b, _ := io.ReadAll(r.Body)
		*seenBody = b
		return &http.Response{
			StatusCode: status,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
		}, nil
	})}
}

func TestDeepSeekProvider_Name(t *testing.T) {
	require.Equal(t, "deepseek", NewDeepSeekProvider("key", nil).Name())
}

func TestManagerBuildsDeepSeekProvider(t *testing.T) {
	p := (&Manager{}).buildProvider(ProviderConfig{Type: ProviderTypeDeepSeek, APIKey: "k"}, nil)
	require.IsType(t, &DeepSeekProvider{}, p)
}

func TestDeepSeekProvider_Search(t *testing.T) {
	var seen http.Request
	var seenBody []byte
	resp := `{"results":[` +
		`{"title":"DeepSeek API Docs","url":"https://api-docs.deepseek.com","snippet":"Short snippet","summary":"Detailed summary for LLM","date":"2026-06-01"},` +
		`{"title":"Fallback Snippet","url":"https://example.com","snippet":"Only snippet here","summary":"","date":null}]}`
	p := NewDeepSeekProvider("sk-ds-key", deepseekTestClient(http.StatusOK, resp, &seen, &seenBody))

	out, err := p.Search(context.Background(), SearchRequest{Query: "DeepSeek 搜索接口", MaxResults: 8})

	require.NoError(t, err)
	require.Equal(t, http.MethodPost, seen.Method)
	require.Equal(t, "https://api.deepseek.com/v1/tools/search", seen.URL.String())
	require.Equal(t, "Bearer sk-ds-key", seen.Header.Get("Authorization"))
	require.Equal(t, "application/json", seen.Header.Get("Content-Type"))

	var body map[string]any
	require.NoError(t, json.Unmarshal(seenBody, &body))
	require.Equal(t, map[string]any{
		"query":        "DeepSeek 搜索接口",
		"count":        float64(8),
		"need_content": false,
	}, body)

	require.Equal(t, "DeepSeek 搜索接口", out.Query)
	require.Equal(t, []SearchResult{
		{URL: "https://api-docs.deepseek.com", Title: "DeepSeek API Docs", Snippet: "Detailed summary for LLM", PageAge: "2026-06-01"},
		{URL: "https://example.com", Title: "Fallback Snippet", Snippet: "Only snippet here"},
	}, out.Results)
}

func TestDeepSeekProvider_TruncatesLongQueryAndCapsCount(t *testing.T) {
	var seen http.Request
	var seenBody []byte
	p := NewDeepSeekProvider("k", deepseekTestClient(http.StatusOK, `{"results":[]}`, &seen, &seenBody))

	longQuery := strings.Repeat("搜", 150)
	out, err := p.Search(context.Background(), SearchRequest{Query: longQuery, MaxResults: 100})

	require.NoError(t, err)
	require.Equal(t, 128, len([]rune(out.Query)))

	var body map[string]any
	require.NoError(t, json.Unmarshal(seenBody, &body))
	require.Equal(t, float64(50), body["count"])
	query, ok := body["query"].(string)
	require.True(t, ok)
	require.Equal(t, 128, len([]rune(query)))
}

func TestDeepSeekProvider_SearchHTTPError(t *testing.T) {
	var seen http.Request
	var seenBody []byte
	p := NewDeepSeekProvider("bad", deepseekTestClient(http.StatusUnauthorized, `{"error":"invalid api key"}`, &seen, &seenBody))

	_, err := p.Search(context.Background(), SearchRequest{Query: "test"})

	require.ErrorContains(t, err, "deepseek: status 401")
}
