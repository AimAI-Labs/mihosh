package service

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIPResolverCoalescesConcurrentProbes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("probe fixture uses sh")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	counter := filepath.Join(dir, "probes")
	t.Setenv("MIHOSH_TEST_DOCKER_PROBES", counter)
	script := "#!/bin/sh\nprintf x >> \"$MIHOSH_TEST_DOCKER_PROBES\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0700))

	resolver := NewIPResolver()
	start := make(chan struct{})
	var calls sync.WaitGroup
	for range 16 {
		calls.Go(func() {
			<-start
			resolver.Resolve("172.17.0.2")
		})
	}
	close(start)
	calls.Wait()
	data, err := os.ReadFile(counter)
	require.NoError(t, err)
	require.Equal(t, "x", string(data))
}
