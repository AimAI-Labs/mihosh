package core

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestWindowsJobClosesChild(t *testing.T) {
	if os.Getenv("MIHOSH_TEST_JOB_CHILD") == "1" {
		time.Sleep(time.Minute)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestWindowsJobClosesChild$")
	cmd.Env = append(os.Environ(), "MIHOSH_TEST_JOB_CHILD=1")
	ConfigureProcess(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	closeJob, err := AttachProcess(cmd)
	if err != nil {
		cancel()
		_ = cmd.Wait()
		t.Fatal(err)
	}
	closeJob()
	var exit *exec.ExitError
	if err := cmd.Wait(); !errors.As(err, &exit) || ctx.Err() != nil {
		t.Fatalf("child did not exit on job close: wait=%v context=%v", err, ctx.Err())
	}
}
