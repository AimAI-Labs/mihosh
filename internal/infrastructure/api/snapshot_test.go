package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
)

func TestSnapshotCapacityHintsPreserveJSONSemantics(t *testing.T) {
	padding := strings.Repeat("{\"id\":1,\"payload\":\"x\"},", 250) + "{}"
	for _, fields := range []string{"", ",\"connections\":null,\"rules\":null", ",\"connections\":[],\"rules\":[]",
		",\"connections\":[{\"id\":\"a\"}],\"rules\":[{\"payload\":\"test\"}]", ",\"rules\":1,\"connections\":1", ","} {
		body := []byte("{\"nested\":[" + padding + "]" + fields + "}")
		for _, v := range []any{ConnectionsData{}, model.ConnectionsResponse{}, model.RulesResponse{}} {
			got, want := reflect.New(reflect.TypeOf(v)).Interface(), reflect.New(reflect.TypeOf(v)).Interface()
			err, ref := decodeSnapshot(body, got), json.Unmarshal(body, want)
			if (err == nil) != (ref == nil) || ref == nil && !reflect.DeepEqual(got, want) {
				t.Fatalf("decode changed %T with fields %q: got %v, want %v", v, fields, err, ref)
			}
		}
	}
}

func TestControllerBodyLimitIndependentOfContentLength(t *testing.T) {
	for _, length := range []int64{-1, 0, 1, 4, 1 << 40} {
		for _, body := range []string{"", "1234", "12345"} {
			resp := &http.Response{Body: io.NopCloser(strings.NewReader(body)), ContentLength: length}
			data, err := readControllerBody(resp, 4)
			if len(body) > 4 {
				if err != ErrResponseTooLarge || data != nil {
					t.Fatalf("accepted oversized response with declared length %d", length)
				}
			} else if err != nil || string(data) != body {
				t.Fatalf("read %q with declared length %d: %v", data, length, err)
			}
		}
	}
}

func TestWSStreamTransfersIndependentSnapshots(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		payload := strings.Repeat("x", 1<<20)
		for i, id := range []string{"first", "second", "third", "last"} {
			if i == 2 {
				payload = ""
			}
			if err := conn.WriteJSON(ConnectionsData{Connections: []model.Connection{{ID: id, RulePayload: payload}}}); err != nil {
				return
			}
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var snapshots []ConnectionsData
	healthy, _ := readWSStream(ctx, server.URL, "ws"+strings.TrimPrefix(server.URL, "http"), 7, maxControllerSnapshot, time.Second*3, func() {}, func(data ConnectionsData, generation uint64) {
		if generation != 7 {
			t.Fatal("wrong generation")
		}
		snapshots = append(snapshots, data)
	})
	if !healthy || len(snapshots) != 4 {
		t.Fatalf("got %d snapshots", len(snapshots))
	}
	for i, id := range []string{"first", "second", "third", "last"} {
		rows := snapshots[i].Connections
		if len(rows) != 1 || rows[0].ID != id || (len(rows[0].RulePayload) == 1<<20) != (i < 2) {
			t.Fatalf("snapshot %d changed when the stream buffer was reused", i)
		}
	}
}
