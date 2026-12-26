package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
)

type snapshotTransport []byte

func (body snapshotTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body))}, nil
}

func BenchmarkGetConnections(b *testing.B) {
	data := model.ConnectionsResponse{Connections: make([]model.Connection, 1000)}
	for i := range data.Connections {
		data.Connections[i] = model.Connection{ID: strconv.Itoa(i), Metadata: model.Metadata{Host: "test.invalid", Network: "tcp", Process: "Client"}, Chains: []string{"DIRECT"}, Download: int64(i)}
	}
	body, err := json.Marshal(data)
	if err != nil {
		b.Fatal(err)
	}
	c := &Client{baseURL: "http://controller.invalid", httpClient: &http.Client{Transport: snapshotTransport(body)}}
	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	for b.Loop() {
		response, err := c.GetConnections()
		if err != nil || len(response.Connections) != len(data.Connections) {
			b.Fatal("invalid snapshot", err)
		}
	}
}
