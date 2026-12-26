package api

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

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
