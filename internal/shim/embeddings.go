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

package shim

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"

	"github.com/kubermatic-labs/watsonx-openai-shim/internal/watsonx"
)

const (
	encodingFormatFloat  = "float"
	encodingFormatBase64 = "base64"
)

func (h *Handler) handleEmbeddings(w http.ResponseWriter, r *http.Request) {
	req, inputs, err := decodeEmbeddingsRequest(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, errorTypeInvalidRequest, err.Error())
		return
	}

	start := h.now()
	logger := loggerFrom(r.Context())

	resp, err := h.client.Embeddings(r.Context(), &watsonx.EmbeddingsRequest{ModelID: req.Model, Inputs: inputs})
	if err != nil {
		if r.Context().Err() != nil {
			logger.Info("Client canceled embeddings", "model", req.Model)
			return
		}

		logger.Error("Embeddings failed", "model", req.Model, "error", err)

		var apiErr *watsonx.APIError
		if errors.As(err, &apiErr) && isClientError(apiErr.StatusCode) {
			writeError(w, r, apiErr.StatusCode, errorTypeInvalidRequest, apiErr.Message)
			return
		}

		writeError(w, r, http.StatusBadGateway, errorTypeUpstream, err.Error())
		return
	}

	embeddings, err := toEmbeddingsResponse(req, resp, len(inputs))
	if err != nil {
		logger.Error("Embeddings failed", "model", req.Model, "error", err)
		writeError(w, r, http.StatusBadGateway, errorTypeUpstream, err.Error())
		return
	}

	logger.Info("Embeddings", "model", req.Model, "inputs", len(inputs), "duration", h.now().Sub(start))
	writeJSON(w, r, http.StatusOK, embeddings)
}

// decodeEmbeddingsRequest decodes and validates the request and returns its inputs as a list.
func decodeEmbeddingsRequest(body io.Reader) (*EmbeddingsRequest, []string, error) {
	dec := json.NewDecoder(body)

	var req EmbeddingsRequest
	if err := dec.Decode(&req); err != nil {
		return nil, nil, invalidRequest("decode body: %v", err)
	}

	// Decode stops after the first value, so anything but whitespace after it is rejected here.
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, nil, invalidRequest("decode body: unexpected data after the request object")
	}

	if req.Model == "" {
		return nil, nil, invalidRequest("model is required")
	}

	switch req.EncodingFormat {
	case "", encodingFormatFloat, encodingFormatBase64:
	default:
		return nil, nil, invalidRequest("unsupported encoding_format %q", req.EncodingFormat)
	}

	// watsonx returns the model's native dimensions only.
	if req.Dimensions != nil {
		return nil, nil, invalidRequest("dimensions is not supported")
	}

	inputs, err := embeddingInputs(req.Input)
	if err != nil {
		return nil, nil, err
	}

	return &req, inputs, nil
}

// embeddingInputs accepts a string or an array of strings.
func embeddingInputs(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, invalidRequest("input is required")
	}

	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		return []string{single}, nil
	}

	var list []string
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, invalidRequest("input must be a string or an array of strings")
	}

	if len(list) == 0 {
		return nil, invalidRequest("input must not be empty")
	}

	return list, nil
}

func toEmbeddingsResponse(req *EmbeddingsRequest, resp *watsonx.EmbeddingsResponse, inputs int) (*EmbeddingsResponse, error) {
	if len(resp.Results) != inputs {
		return nil, fmt.Errorf("watsonx returned %d embeddings for %d inputs", len(resp.Results), inputs)
	}

	data := make([]Embedding, 0, len(resp.Results))
	for i, result := range resp.Results {
		var embedding any = result.Embedding
		if req.EncodingFormat == encodingFormatBase64 {
			embedding = encodeBase64(result.Embedding)
		}

		data = append(data, Embedding{Object: "embedding", Index: i, Embedding: embedding})
	}

	return &EmbeddingsResponse{
		Object: "list",
		Data:   data,
		Model:  req.Model,
		Usage:  EmbeddingsUsage{PromptTokens: resp.InputTokenCount, TotalTokens: resp.InputTokenCount},
	}, nil
}

// encodeBase64 encodes the vector as little-endian float32 values, like the OpenAI API does.
func encodeBase64(vector []float64) string {
	buf := make([]byte, 4*len(vector))
	for i, v := range vector {
		binary.LittleEndian.PutUint32(buf[4*i:], math.Float32bits(float32(v)))
	}

	return base64.StdEncoding.EncodeToString(buf)
}
