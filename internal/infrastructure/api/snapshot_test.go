package api

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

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
