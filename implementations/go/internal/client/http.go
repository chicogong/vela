package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// HTTPClient calls Vela REST API over HTTP.
// Use with --server flag for remote mode.
type HTTPClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewHTTPClient creates an HTTP client that talks to a Vela server.
func NewHTTPClient(serverURL string) *HTTPClient {
	return &HTTPClient{
		baseURL: serverURL,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				MaxIdleConns:        100,
				MaxIdleConnsPerHost: 10,
				IdleConnTimeout:     90 * time.Second,
			},
		},
	}
}

// Close is a no-op for HTTPClient (satisfies closer pattern).
func (c *HTTPClient) Close() error {
	return nil
}

func (c *HTTPClient) Store(ctx context.Context, p *StoreParams) (*StoreResult, error) {
	body, _ := json.Marshal(p)
	resp, err := c.doRequest(ctx, "POST", "/v1/ingest", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, c.parseError(resp)
	}

	var result StoreResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode store response: %w", err)
	}
	return &result, nil
}

func (c *HTTPClient) Compile(ctx context.Context, p *CompileParams) (*CompileResult, error) {
	body, _ := json.Marshal(p)
	resp, err := c.doRequest(ctx, "POST", "/v1/compile", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK {
		return nil, c.parseError(resp)
	}

	var result CompileResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode compile response: %w", err)
	}
	return &result, nil
}

func (c *HTTPClient) GetEntity(ctx context.Context, p *GetEntityParams) (*GetEntityResult, error) {
	path := fmt.Sprintf("/v1/entities/%s?relation_depth=%d", p.ID, p.RelationDepth)
	resp, err := c.doRequest(ctx, "GET", path, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, c.parseError(resp)
	}

	var result GetEntityResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode entity response: %w", err)
	}
	return &result, nil
}

func (c *HTTPClient) QueryEntities(ctx context.Context, p *QueryEntitiesParams) (*QueryEntitiesResult, error) {
	body, _ := json.Marshal(p)
	resp, err := c.doRequest(ctx, "POST", "/v1/entities/query", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, c.parseError(resp)
	}

	var result QueryEntitiesResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode query entities response: %w", err)
	}
	return &result, nil
}

func (c *HTTPClient) CompileStatus(ctx context.Context, p *CompileStatusParams) (*CompileStatusResult, error) {
	path := fmt.Sprintf("/v1/compile/%s", p.JobID)
	resp, err := c.doRequest(ctx, "GET", path, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, c.parseError(resp)
	}

	var result CompileStatusResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode compile status response: %w", err)
	}
	return &result, nil
}

func (c *HTTPClient) ListCompileJobs(ctx context.Context, p *ListCompileJobsParams) ([]CompileStatusResult, error) {
	path := "/v1/compile"
	if p.Collection != "" {
		path += "?collection=" + p.Collection
	}
	resp, err := c.doRequest(ctx, "GET", path, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, c.parseError(resp)
	}

	var results []CompileStatusResult
	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
		return nil, fmt.Errorf("failed to decode compile jobs response: %w", err)
	}
	return results, nil
}

func (c *HTTPClient) Find(ctx context.Context, p *FindParams) (*FindResult, error) {
	// Build request body with filters included
	type findRequest struct {
		Query          string   `json:"query"`
		Collection     string   `json:"collection"`
		Mode           string   `json:"mode,omitempty"`
		TopK           int      `json:"top_k,omitempty"`
		ExpandEntities bool     `json:"expand_entities,omitempty"`
		RelationDepth  int      `json:"relation_depth,omitempty"`
		Filters        []Filter `json:"filters,omitempty"`
	}
	body, _ := json.Marshal(findRequest{
		Query:          p.Query,
		Collection:     p.Collection,
		Mode:           p.Mode,
		TopK:           p.TopK,
		ExpandEntities: p.ExpandEntities,
		RelationDepth:  p.RelationDepth,
		Filters:        p.Filters,
	})
	resp, err := c.doRequest(ctx, "POST", "/v1/search", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, c.parseError(resp)
	}

	var result FindResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode find response: %w", err)
	}
	return &result, nil
}

func (c *HTTPClient) Delete(ctx context.Context, p *DeleteParams) (*DeleteResult, error) {
	body, _ := json.Marshal(p)
	resp, err := c.doRequest(ctx, "DELETE", "/v1/ingest", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, c.parseError(resp)
	}

	var result DeleteResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode delete response: %w", err)
	}
	return &result, nil
}

func (c *HTTPClient) Suggest(ctx context.Context, p *SuggestParams) (*SuggestResult, error) {
	body, _ := json.Marshal(p)
	resp, err := c.doRequest(ctx, "POST", "/v1/suggest", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, c.parseError(resp)
	}

	var result SuggestResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode suggest response: %w", err)
	}
	return &result, nil
}

// doRequest sends an HTTP request to the Vela server.
func (c *HTTPClient) doRequest(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	url := c.baseURL + path

	var bodyReader io.Reader
	if body != nil {
		bodyReader = bytes.NewReader(body)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	return c.httpClient.Do(req)
}

// parseError extracts error information from a non-2xx response.
func (c *HTTPClient) parseError(resp *http.Response) error {
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	var errResp struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}

	if err := json.Unmarshal(respBody, &errResp); err == nil && errResp.Error.Message != "" {
		return fmt.Errorf("%s: %s (HTTP %d)", errResp.Error.Code, errResp.Error.Message, resp.StatusCode)
	}

	return fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(respBody))
}

// Ensure HTTPClient implements Client interface.
var _ Client = (*HTTPClient)(nil)
