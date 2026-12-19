package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLaunchdServiceLifecycleAndXMLEscaping(t *testing.T) {
	root := filepath.Join(t.TempDir(), "root&test<1>")
	agents := filepath.Join(t.TempDir(), "LaunchAgents")
	var calls []string
	printErr := errors.New("not loaded")
	printOut := ""

	svc := &LaunchdService{
		Root:            root,
		LaunchAgentsDir: agents,
		UID:             501,
		Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			calls = append(calls, name+" "+strings.Join(args, " "))
			if name == "launchctl" && len(args) > 0 && args[0] == "print" {
				return []byte(printOut), printErr
			}
			return nil, nil
		},
	}

	ctx := context.Background()
	if err := svc.Install(ctx, "/Applications/mihosh & bin"); err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	data, err := os.ReadFile(svc.plistPath())
	if err != nil {
		t.Fatalf("read plist: %v", err)
	}
	text := string(data)
	if !strings.HasPrefix(text, darwinPlistMarker) {
		t.Fatal("missing ownership marker")
	}
	if !strings.Contains(text, "&amp;") || !strings.Contains(text, "&lt;1&gt;") {
		t.Fatalf("expected XML escaping in plist, got:\n%s", text)
	}

	// Enable sets RunAtLoad true; start bootstraps when not yet loaded.
	if err := svc.Action(ctx, "enable"); err != nil {
		t.Fatalf("enable failed: %v", err)
	}
	if st, err := svc.Status(ctx); err != nil || !st.Installed || !st.Enabled || st.Running {
		t.Fatalf("unexpected status after enable: %+v err=%v", st, err)
	}
	if err := svc.Action(ctx, "start"); err != nil {
		t.Fatalf("start failed: %v", err)
	}
	if !strings.Contains(calls[len(calls)-1], "launchctl bootstrap gui/501") {
		t.Fatalf("expected bootstrap call, got %v", calls)
	}

	// Once loaded, status reports running and restart uses kickstart -k.
	printErr = nil
	printOut = "gui/501/io.mihosh = {\n\tstate = running\n\tpid = 1234\n}\n"
	if st, err := svc.Status(ctx); err != nil || !st.Running {
		t.Fatalf("expected running status, got %+v err=%v", st, err)
	}
	if err := svc.Action(ctx, "restart"); err != nil {
		t.Fatalf("restart failed: %v", err)
	}
	if !strings.Contains(calls[len(calls)-1], "launchctl kickstart -k gui/501/") {
		t.Fatalf("expected kickstart call, got %v", calls)
	}

	// Disable flips RunAtLoad back to false; uninstall removes plist.
	if err := svc.Action(ctx, "disable"); err != nil {
		t.Fatalf("disable failed: %v", err)
	}
	if st, err := svc.Status(ctx); err != nil || st.Enabled {
		t.Fatalf("expected disabled status, got %+v err=%v", st, err)
	}
	if err := svc.Action(ctx, "uninstall"); err != nil {
		t.Fatalf("uninstall failed: %v", err)
	}
	if _, err := os.Stat(svc.plistPath()); !os.IsNotExist(err) {
		t.Fatalf("expected plist removed, err=%v", err)
	}

	// Ownership guard rejects foreign plist.
	if err := os.MkdirAll(agents, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(svc.plistPath(), []byte("<plist/>"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := svc.Install(ctx, "/usr/local/bin/mihosh"); err == nil {
		t.Fatal("expected ownership refusal for foreign plist")
	}
}
