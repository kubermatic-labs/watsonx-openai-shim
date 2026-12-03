/*
Copyright 2026 The Kubermatic Kubernetes Platform contributors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package watsonx

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

const (
	embeddingsPath = "/ml/v1/text/embeddings"

	// embeddingsAPIVersion is the version query parameter of the embeddings endpoint.
	embeddingsAPIVersion = "2023-10-25"
)

// EmbeddingsRequest is the body of a watsonx embeddings request.
// The client sets the project ID.
type EmbeddingsRequest struct {
	ModelID   string   `json:"model_id"`
	ProjectID string   `json:"project_id"`
	Inputs    []string `json:"inputs"`
}

// EmbeddingsResponse is the response of a watsonx embeddings request.
// The results are in the order of the inputs.
type EmbeddingsResponse struct {
	ModelID         string            `json:"model_id"`
	Results         []EmbeddingResult `json:"results"`
	InputTokenCount int               `json:"input_token_count"`
}

// EmbeddingResult is the embedding of one input.
type EmbeddingResult struct {
	Embedding []float64 `json:"embedding"`
}

// Embeddings requests the embeddings of the inputs.
func (c *Client) Embeddings(ctx context.Context, req *EmbeddingsRequest) (*EmbeddingsResponse, error) {
	body := *req
	body.ProjectID = c.projectID

	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode watsonx embeddings request: %w", err)
	}

	endpoint := c.baseURL.JoinPath(embeddingsPath)
	endpoint.RawQuery = url.Values{versionParam: {embeddingsAPIVersion}}.Encode()

	resp, err := c.do(ctx, http.MethodPost, endpoint, payload, "application/json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read watsonx embeddings response: %w", err)
	}

	var embResp EmbeddingsResponse
	if err := json.Unmarshal(data, &embResp); err != nil {
		return nil, fmt.Errorf("decode watsonx embeddings response: %w", err)
	}

	return &embResp, nil
}
