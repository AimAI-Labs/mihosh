package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/stretchr/testify/assert"
)

func TestEvalCustomUnlockProbe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("service-ready-us"))
		case "/blocked":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("geo-blocked"))
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("unexpected-payload"))
		}
	}))
	defer srv.Close()

	client := srv.Client()
	ctx := context.Background()

	res := evalCustomUnlockProbe(ctx, client, model.CustomUnlockProbe{
		Name:         "CustomAI",
		URL:          srv.URL + "/ok",
		ExpectStatus: 200,
		MatchText:    "service-ready",
	})
	assert.Equal(t, model.UnlockAvailable, res.Status)

	res = evalCustomUnlockProbe(ctx, client, model.CustomUnlockProbe{
		Name:         "CustomAI",
		URL:          srv.URL + "/blocked",
		ExpectStatus: 200,
	})
	assert.Equal(t, model.UnlockRestricted, res.Status)

	res = evalCustomUnlockProbe(ctx, client, model.CustomUnlockProbe{
		Name:      "CustomAI",
		URL:       srv.URL + "/other",
		MatchText: "service-ready",
	})
	assert.Equal(t, model.UnlockRestricted, res.Status)

	res = evalCustomUnlockProbe(ctx, client, model.CustomUnlockProbe{
		Name: "Invalid",
		URL:  "://bad-url",
	})
	assert.Equal(t, model.UnlockFailed, res.Status)
}

func TestCheckCustomUnlockRequiresValidProxy(t *testing.T) {
	res := CheckCustomUnlock(context.Background(), "", model.CustomUnlockProbe{
		Name: "OpenAI",
		URL:  "https://api.openai.com",
	})
	assert.Equal(t, model.UnlockFailed, res.Status)
}
