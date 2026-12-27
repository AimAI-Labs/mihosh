package core

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestWindowsJobClosesChild(t *testing.T) {
	if os.Getenv("MIHOSH_TEST_JOB_CHILD") == "1" {
		_, _ = fmt.Fprintln(os.Stdout, "ready")
		time.Sleep(time.Minute)
		_, _ = fmt.Fprintln(os.Stdout, "done")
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
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	closeJob, err := AttachProcess(cmd)
	if err != nil {
		cancel()
		_ = cmd.Wait()
		t.Fatal(err)
	}
	ready := make(chan bool, 1)
	done := make(chan bool, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		sawReady := false
		sawDone := false
		for scanner.Scan() {
			switch scanner.Text() {
			case "ready":
				if !sawReady {
					sawReady = true
					ready <- true
				}
			case "done":
				sawDone = true
			}
		}
		if !sawReady {
			ready <- false
		}
		done <- sawDone
	}()
	var sawReady bool
	select {
	case sawReady = <-ready:
	case <-ctx.Done():
		closeJob()
		_ = cmd.Wait()
		t.Fatalf("child did not become ready before timeout: %v", ctx.Err())
	}
	if !sawReady {
		closeJob()
		_ = cmd.Wait()
		t.Fatal("child exited before signaling ready")
	}
	closeJob()
	sawDone := <-done
	var exit *exec.ExitError
	err = cmd.Wait()
	if ctx.Err() != nil {
		t.Fatalf("child did not exit promptly on job close: wait=%v context=%v", err, ctx.Err())
	}
	if err != nil && !errors.As(err, &exit) {
		t.Fatalf("unexpected wait error on job close: %v", err)
	}
	if sawDone {
		t.Fatal("child finished sleeping instead of being terminated by job close")
	}
}
