package host

import (
	"context"
	"strings"
	"testing"
)

func TestDarwinNetworkFourKeyInvariantAndRoundTrip(t *testing.T) {
	var writes []string
	netImpl := &DarwinNetwork{
		Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			if len(args) == 0 {
				return nil, nil
			}
			switch args[0] {
			case "-listallnetworkservices":
				return []byte("An asterisk (*) denotes that a network service is disabled.\nWi-Fi\n*Bluetooth PAN\nEthernet\n"), nil
			case "-getwebproxy", "-getsecurewebproxy", "-getsocksfirewallproxy":
				return []byte("Enabled: No\nServer: \nPort: 0\n"), nil
			case "-getproxybypassdomains":
				return []byte("There aren't any bypass domains set on " + args[1] + ".\n"), nil
			default:
				writes = append(writes, name+" "+strings.Join(args, " "))
				return nil, nil
			}
		},
	}

	// Empty cache still returns all four canonical keys.
	emptyTarget := netImpl.ProxyTarget(7890)
	for _, key := range []string{darwinKeyWebProxy, darwinKeySecureWebProxy, darwinKeySOCKSProxy, darwinKeyProxyBypassDomain} {
		if !emptyTarget[key].Exists {
			t.Fatalf("missing canonical key %q in empty ProxyTarget", key)
		}
	}

	ctx := context.Background()
	before, err := netImpl.ReadProxy(ctx)
	if err != nil {
		t.Fatalf("ReadProxy failed: %v", err)
	}
	for _, key := range []string{darwinKeyWebProxy, darwinKeySecureWebProxy, darwinKeySOCKSProxy, darwinKeyProxyBypassDomain} {
		if !before[key].Exists {
			t.Fatalf("missing canonical key %q in ReadProxy", key)
		}
	}

	target := netImpl.ProxyTarget(7890)
	if err := netImpl.WriteProxy(ctx, target); err != nil {
		t.Fatalf("WriteProxy(target) failed: %v", err)
	}
	joined := strings.Join(writes, "\n")
	if !strings.Contains(joined, "-setwebproxy Wi-Fi 127.0.0.1 7890") ||
		!strings.Contains(joined, "-setsecurewebproxy Ethernet 127.0.0.1 7890") ||
		!strings.Contains(joined, "-setsocksfirewallproxystate Wi-Fi on") ||
		!strings.Contains(joined, "-setproxybypassdomains Wi-Fi localhost 127.0.0.1 ::1 *.local") {
		t.Fatalf("unexpected WriteProxy commands:\n%s", joined)
	}
	if strings.Contains(joined, "Bluetooth PAN") {
		t.Fatalf("disabled service should not be modified:\n%s", joined)
	}

	// Restore original snapshot (empty bypass uses "Empty").
	writes = nil
	if err := netImpl.WriteProxy(ctx, before); err != nil {
		t.Fatalf("WriteProxy(before) failed: %v", err)
	}
	restored := strings.Join(writes, "\n")
	if !strings.Contains(restored, "-setwebproxystate Wi-Fi off") ||
		!strings.Contains(restored, "-setproxybypassdomains Wi-Fi Empty") {
		t.Fatalf("unexpected restore commands:\n%s", restored)
	}

	// TUN remains honestly scoped to Linux.
	if err := netImpl.CheckTUN(ctx, "", TUN{}); err == nil {
		t.Fatal("expected CheckTUN error on Darwin")
	}
}
