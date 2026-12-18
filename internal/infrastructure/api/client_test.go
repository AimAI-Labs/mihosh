package api

import (
	"sync"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
)

func TestClientNewHTTPClientWithProxyConcurrentAndZero(t *testing.T) {
	var zero Client
	if hc, err := zero.NewHTTPClientWithProxy(""); err != nil || hc == nil {
		t.Fatalf("zero client NewHTTPClientWithProxy(\"\") failed: hc=%v err=%v", hc, err)
	}

	client := NewClient(config.MihomoEndpoint{ExternalController: "127.0.0.1:9090"}, 1500)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for range 20 {
				if i%2 == 0 {
					client.UpdateAccess("127.0.0.1:9091", "sec", ControllerAccessFull)
				} else {
					if _, err := client.NewHTTPClientWithProxy("http://127.0.0.1:7890"); err != nil {
						t.Errorf("NewHTTPClientWithProxy failed: %v", err)
					}
					if _, err := client.NewHTTPClientWithProxy(""); err != nil {
						t.Errorf("NewHTTPClientWithProxy empty failed: %v", err)
					}
				}
			}
		}(i)
	}
	wg.Wait()
}
