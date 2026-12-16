package websearch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	deepseekSearchEndpoint = "https://api.deepseek.com/v1/tools/search"
	deepseekProviderName   = "deepseek"
	deepseekMaxQueryRunes  = 128
	deepseekMaxCount       = 50
)

// DeepSeekProvider implements web search via the DeepSeek official Search API.
type DeepSeekProvider struct {
	apiKey     string
	httpClient *http.Client
}

// NewDeepSeekProvider creates a DeepSeek Search provider.
// The caller is responsible for configuring the http.Client with proxy/timeouts.
func NewDeepSeekProvider(apiKey string, httpClient *http.Client) *DeepSeekProvider {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &DeepSeekProvider{apiKey: apiKey, httpClient: httpClient}
}

func (d *DeepSeekProvider) Name() string { return deepseekProviderName }

func (d *DeepSeekProvider) Search(ctx context.Context, req SearchRequest) (*SearchResponse, error) {
	query := truncateDeepSeekQuery(req.Query)
	if query == "" {
		return nil, fmt.Errorf("deepseek: empty search query")
	}

	count := req.MaxResults
	if count <= 0 {
		count = defaultMaxResults
	}
	if count > deepseekMaxCount {
		count = deepseekMaxCount
	}

	payload := deepseekSearchRequest{
		Query:       query,
		Count:       count,
		NeedContent: false,
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("deepseek: encode request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, deepseekSearchEndpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("deepseek: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+d.apiKey)

	resp, err := d.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("deepseek: request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
	if err != nil {
		return nil, fmt.Errorf("deepseek: read body: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("deepseek: status %d: %s", resp.StatusCode, truncateBody(body))
	}

	var raw deepseekSearchResponse
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("deepseek: decode response: %w", err)
	}

	results := make([]SearchResult, 0, len(raw.Results))
	for _, r := range raw.Results {
		urlStr := strings.TrimSpace(r.URL)
		if urlStr == "" {
			continue
		}
		snippet := strings.TrimSpace(r.Summary)
		if snippet == "" {
			snippet = strings.TrimSpace(r.Snippet)
		}
		results = append(results, SearchResult{
			URL:     urlStr,
			Title:   strings.TrimSpace(r.Title),
			Snippet: snippet,
			PageAge: strings.TrimSpace(r.Date),
		})
	}

	return &SearchResponse{Results: results, Query: query}, nil
}

func truncateDeepSeekQuery(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	if len(runes) <= deepseekMaxQueryRunes {
		return trimmed
	}
	return strings.TrimSpace(string(runes[:deepseekMaxQueryRunes]))
}

type deepseekSearchRequest struct {
	Query       string `json:"query"`
	Count       int    `json:"count"`
	NeedContent bool   `json:"need_content"`
}

type deepseekSearchResponse struct {
	Results []deepseekSearchResult `json:"results"`
}

type deepseekSearchResult struct {
	Title    string `json:"title"`
	URL      string `json:"url"`
	Snippet  string `json:"snippet"`
	Summary  string `json:"summary"`
	SiteName string `json:"site_name"`
	Date     string `json:"date"`
}
