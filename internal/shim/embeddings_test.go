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
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kubermatic-labs/watsonx-openai-shim/internal/watsonx"
)

const testEmbeddingModel = "ibm/granite-embedding-278m-multilingual"

func postEmbeddings(t *testing.T, srv *httptest.Server, body string) testResponse {
	t.Helper()

	return doRequest(t, http.MethodPost, srv.URL+"/v1/embeddings", body)
}

func testEmbeddingsResponse() *watsonx.EmbeddingsResponse {
	return &watsonx.EmbeddingsResponse{
		ModelID: testEmbeddingModel,
		Results: []watsonx.EmbeddingResult{
			{Embedding: []float64{0.5, -1}},
			{Embedding: []float64{0.25, 2}},
		},
		InputTokenCount: 7,
	}
}

func TestEmbeddings(t *testing.T) {
	tests := []struct {
		name           string
		body           string
		expectedInputs []string
		expected       string
	}{
		{
			name:           "array input",
			body:           `{"model":"` + testEmbeddingModel + `","input":["Hallo","Welt"]}`,
			expectedInputs: []string{"Hallo", "Welt"},
			expected: `{"object":"list","data":[` +
				`{"object":"embedding","index":0,"embedding":[0.5,-1]},` +
				`{"object":"embedding","index":1,"embedding":[0.25,2]}],` +
				`"model":"` + testEmbeddingModel + `","usage":{"prompt_tokens":7,"total_tokens":7}}`,
		},
		{
			// Little-endian float32: 0.5 = 0000003f, -1 = 000080bf, 0.25 = 0000803e, 2 = 00000040.
			name:           "base64",
			body:           `{"model":"` + testEmbeddingModel + `","input":["Hallo","Welt"],"encoding_format":"base64"}`,
			expectedInputs: []string{"Hallo", "Welt"},
			expected: `{"object":"list","data":[` +
				`{"object":"embedding","index":0,"embedding":"AAAAPwAAgL8="},` +
				`{"object":"embedding","index":1,"embedding":"AACAPgAAAEA="}],` +
				`"model":"` + testEmbeddingModel + `","usage":{"prompt_tokens":7,"total_tokens":7}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &fakeClient{embeddings: testEmbeddingsResponse()}
			resp := postEmbeddings(t, newTestServer(t, client), tt.body)

			require.Equal(t, http.StatusOK, resp.status, string(resp.body))
			assert.JSONEq(t, tt.expected, string(resp.body))
			assert.Equal(t, &watsonx.EmbeddingsRequest{ModelID: testEmbeddingModel, Inputs: tt.expectedInputs}, client.embeddingsReq)
		})
	}
}

func TestEmbeddingsStringInput(t *testing.T) {
	client := &fakeClient{embeddings: &watsonx.EmbeddingsResponse{
		Results:         []watsonx.EmbeddingResult{{Embedding: []float64{1}}},
		InputTokenCount: 2,
	}}
	resp := postEmbeddings(t, newTestServer(t, client), `{"model":"m","input":"Hallo Welt","encoding_format":"float"}`)

	require.Equal(t, http.StatusOK, resp.status, string(resp.body))
	assert.Equal(t, []string{"Hallo Welt"}, client.embeddingsReq.Inputs)
}

func TestEmbeddingsErrors(t *testing.T) {
	tests := []struct {
		name           string
		client         *fakeClient
		body           string
		expectedStatus int
		expectedType   string
	}{
		{
			name:           "missing model",
			client:         &fakeClient{},
			body:           `{"input":"x"}`,
			expectedStatus: http.StatusBadRequest,
			expectedType:   errorTypeInvalidRequest,
		},
		{
			name:           "missing input",
			client:         &fakeClient{},
			body:           `{"model":"m"}`,
			expectedStatus: http.StatusBadRequest,
			expectedType:   errorTypeInvalidRequest,
		},
		{
			name:           "empty input",
			client:         &fakeClient{},
			body:           `{"model":"m","input":[]}`,
			expectedStatus: http.StatusBadRequest,
			expectedType:   errorTypeInvalidRequest,
		},
		{
			name:           "token input",
			client:         &fakeClient{},
			body:           `{"model":"m","input":[1,2,3]}`,
			expectedStatus: http.StatusBadRequest,
			expectedType:   errorTypeInvalidRequest,
		},
		{
			name:           "dimensions",
			client:         &fakeClient{},
			body:           `{"model":"m","input":"x","dimensions":256}`,
			expectedStatus: http.StatusBadRequest,
			expectedType:   errorTypeInvalidRequest,
		},
		{
			name:           "unknown encoding format",
			client:         &fakeClient{},
			body:           `{"model":"m","input":"x","encoding_format":"int8"}`,
			expectedStatus: http.StatusBadRequest,
			expectedType:   errorTypeInvalidRequest,
		},
		{
			name:           "unknown model",
			client:         &fakeClient{err: &watsonx.APIError{StatusCode: http.StatusNotFound, Message: "Model 'x' is not supported"}},
			body:           `{"model":"x","input":"x"}`,
			expectedStatus: http.StatusNotFound,
			expectedType:   errorTypeInvalidRequest,
		},
		{
			name:           "upstream failure",
			client:         &fakeClient{err: errors.New("call watsonx: connection refused")},
			body:           `{"model":"m","input":"x"}`,
			expectedStatus: http.StatusBadGateway,
			expectedType:   errorTypeUpstream,
		},
		{
			name:           "result count mismatch",
			client:         &fakeClient{embeddings: testEmbeddingsResponse()},
			body:           `{"model":"m","input":"x"}`,
			expectedStatus: http.StatusBadGateway,
			expectedType:   errorTypeUpstream,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := postEmbeddings(t, newTestServer(t, tt.client), tt.body)

			assert.Equal(t, tt.expectedStatus, resp.status, string(resp.body))
			assert.Contains(t, string(resp.body), `"type":"`+tt.expectedType+`"`)
		})
	}
}
