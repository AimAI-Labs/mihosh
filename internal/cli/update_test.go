package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/stretchr/testify/require"
)

func setupCLIUpdateLocale(t *testing.T) {
	t.Helper()
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	t.Cleanup(func() { i18n.SetLanguageOverride("auto") })
}

func TestCLIUpdateArgumentAndOutputValidation(t *testing.T) {
	setupCLIUpdateLocale(t)
	cmd := newUpdateCommandWithService(service.NewUpdateService)
	cmd.SetArgs([]string{"extra"})
	err := cmd.Execute()
	require.Error(t, err)
	require.Equal(t, exitCodeParameter, exitCodeForError(err))

	cmd = newUpdateCommandWithService(service.NewUpdateService)
	cmd.SetArgs([]string{"--output", "xml"})
	err = cmd.Execute()
	require.Error(t, err)
	require.Equal(t, exitCodeParameter, exitCodeForError(err))
}

func TestCLIUpdateCheckFormats(t *testing.T) {
	setupCLIUpdateLocale(t)
	digest := strings.Repeat("a", 64)

	t.Run("up to date", func(t *testing.T) {
		exe := filepath.Join(t.TempDir(), "mihosh")
		require.NoError(t, os.WriteFile(exe, []byte("bin"), 0755))
		for _, format := range []string{"plain", "table", "json"} {
			var out, errBuf bytes.Buffer
			cmd := newUpdateCommandWithService(func() *service.UpdateService {
				return service.NewUpdateService().
					SetTargets("v2.0.0", "linux", "amd64", exe).
					SetHandlers(func(context.Context, string, string, string, string) (*model.UpdateInfo, error) {
						return nil, nil
					}, nil, nil, nil, nil)
			})
			cmd.SetOut(&out)
			cmd.SetErr(&errBuf)
			cmd.SetArgs([]string{"--check", "-o", format})
			require.NoError(t, cmd.Execute())
			if format == "json" {
				var res service.UpdateResult
				require.NoError(t, json.Unmarshal(out.Bytes(), &res))
				require.Equal(t, "up_to_date", res.Status)
				require.True(t, res.CheckOnly)
				require.Equal(t, service.UpdateMethodBinary, res.Method)
			} else {
				require.Contains(t, out.String(), "v2.0.0")
			}
		}
	})

	t.Run("binary available", func(t *testing.T) {
		exe := filepath.Join(t.TempDir(), "mihosh")
		require.NoError(t, os.WriteFile(exe, []byte("bin"), 0755))
		var out, errBuf bytes.Buffer
		applyCalled := false
		cmd := newUpdateCommandWithService(func() *service.UpdateService {
			return service.NewUpdateService().
				SetTargets("v2.0.0", "linux", "amd64", exe).
				SetHandlers(
					func(context.Context, string, string, string, string) (*model.UpdateInfo, error) {
						return &model.UpdateInfo{
							CurrentVersion: "v2.0.0",
							Version:        "v2.1.0",
							ReleaseURL:     "https://github.com/AimAI-Labs/mihosh/releases/tag/v2.1.0",
							DownloadURL:    "https://github.com/AimAI-Labs/mihosh/releases/download/v2.1.0/mihosh-linux-amd64-v2.1.0.gz",
							DownloadSHA256: digest,
						}, nil
					},
					func(context.Context, model.UpdateInfo, string) (string, bool, error) {
						applyCalled = true
						return "", false, nil
					},
					nil, nil, nil,
				)
		})
		cmd.SetOut(&out)
		cmd.SetErr(&errBuf)
		cmd.SetArgs([]string{"--check", "-o", "json"})
		require.NoError(t, cmd.Execute())
		require.False(t, applyCalled)
		var res service.UpdateResult
		require.NoError(t, json.Unmarshal(out.Bytes(), &res))
		require.Equal(t, "available", res.Status)
		require.Equal(t, service.UpdateMethodBinary, res.Method)
		require.Equal(t, "v2.1.0", res.LatestVersion)
	})

	t.Run("homebrew available", func(t *testing.T) {
		root := t.TempDir()
		target := filepath.Join(root, "Cellar", "mihosh", "2.0.0", "bin", "mihosh")
		require.NoError(t, os.MkdirAll(filepath.Dir(target), 0755))
		require.NoError(t, os.WriteFile(target, []byte("bin"), 0755))
		link := filepath.Join(root, "mihosh")
		require.NoError(t, os.Symlink(target, link))

		brewCalled := false
		var out, errBuf bytes.Buffer
		cmd := newUpdateCommandWithService(func() *service.UpdateService {
			return service.NewUpdateService().
				SetTargets("v2.0.0", "linux", "amd64", link).
				SetHandlers(
					func(context.Context, string, string, string, string) (*model.UpdateInfo, error) {
						return &model.UpdateInfo{
							CurrentVersion:  "v2.0.0",
							Version:         "v2.1.0",
							ReleaseURL:      "https://github.com/AimAI-Labs/mihosh/releases/tag/v2.1.0",
							HomebrewManaged: true,
						}, nil
					},
					nil,
					func(string) (string, error) { return "/brew", nil },
					func(context.Context, string, service.UpdateOptions) error {
						brewCalled = true
						return nil
					},
					nil,
				)
		})
		cmd.SetOut(&out)
		cmd.SetErr(&errBuf)
		cmd.SetArgs([]string{"--check", "-o", "table"})
		require.NoError(t, cmd.Execute())
		require.False(t, brewCalled)
		require.Contains(t, out.String(), "homebrew")
		require.Contains(t, out.String(), "brew upgrade mihosh")
	})
}

func TestCLIUpdateApplyBinaryAndHomebrew(t *testing.T) {
	setupCLIUpdateLocale(t)
	digest := strings.Repeat("a", 64)

	t.Run("binary apply plain and json with sudo and service warning", func(t *testing.T) {
		exe := filepath.Join(t.TempDir(), "mihosh")
		require.NoError(t, os.WriteFile(exe, []byte("bin"), 0755))
		for _, format := range []string{"plain", "json"} {
			var out, errBuf bytes.Buffer
			cmd := newUpdateCommandWithService(func() *service.UpdateService {
				return service.NewUpdateService().
					SetTargets("v2.0.0", "linux", "amd64", exe).
					SetHandlers(
						func(context.Context, string, string, string, string) (*model.UpdateInfo, error) {
							return &model.UpdateInfo{
								CurrentVersion: "v2.0.0",
								Version:        "v2.1.0",
								ReleaseURL:     "https://github.com/AimAI-Labs/mihosh/releases/tag/v2.1.0",
								DownloadURL:    "https://github.com/AimAI-Labs/mihosh/releases/download/v2.1.0/mihosh-linux-amd64-v2.1.0.gz",
								DownloadSHA256: digest,
							}, nil
						},
						func(context.Context, model.UpdateInfo, string) (string, bool, error) {
							return "/home/test/.mihosh/bin/mihosh", true, nil
						},
						nil, nil, nil,
					)
			})
			cmd.SetOut(&out)
			cmd.SetErr(&errBuf)
			cmd.SetArgs([]string{"-o", format})
			require.NoError(t, cmd.Execute())
			if format == "json" {
				var res service.UpdateResult
				require.NoError(t, json.Unmarshal(out.Bytes(), &res))
				require.Equal(t, "updated", res.Status)
				require.True(t, res.UsedSudo)
				require.Equal(t, "/home/test/.mihosh/bin/mihosh", res.ServiceBinary)
				require.NotEmpty(t, res.Warnings)
			} else {
				require.Contains(t, out.String(), "sudo")
				require.Contains(t, out.String(), "setcap")
			}
		}
	})

	t.Run("homebrew apply plain streams and json stays clean", func(t *testing.T) {
		for _, format := range []string{"plain", "json"} {
			root := t.TempDir()
			oldTarget := filepath.Join(root, "Cellar", "mihosh", "2.0.0", "bin", "mihosh")
			newTarget := filepath.Join(root, "Cellar", "mihosh", "2.1.0", "bin", "mihosh")
			require.NoError(t, os.MkdirAll(filepath.Dir(oldTarget), 0755))
			require.NoError(t, os.MkdirAll(filepath.Dir(newTarget), 0755))
			require.NoError(t, os.WriteFile(oldTarget, []byte("old"), 0755))
			require.NoError(t, os.WriteFile(newTarget, []byte("new"), 0755))
			link := filepath.Join(root, "mihosh")
			require.NoError(t, os.Symlink(oldTarget, link))

			var out, errBuf bytes.Buffer
			var streamed bool
			cmd := newUpdateCommandWithService(func() *service.UpdateService {
				return service.NewUpdateService().
					SetTargets("v2.0.0", "linux", "amd64", link).
					SetHandlers(
						func(context.Context, string, string, string, string) (*model.UpdateInfo, error) {
							return &model.UpdateInfo{
								CurrentVersion:  "v2.0.0",
								Version:         "v2.1.0",
								ReleaseURL:      "https://github.com/AimAI-Labs/mihosh/releases/tag/v2.1.0",
								HomebrewManaged: true,
							}, nil
						},
						nil,
						func(string) (string, error) { return "/brew", nil },
						func(_ context.Context, _ string, opts service.UpdateOptions) error {
							streamed = opts.StreamCommandOutput
							if opts.StreamCommandOutput && opts.Stdout != nil {
								_, _ = opts.Stdout.Write([]byte("brew output line\n"))
							}
							if err := os.Remove(link); err != nil {
								return err
							}
							return os.Symlink(newTarget, link)
						},
						func(string) (string, error) { return "", nil },
					)
			})
			cmd.SetOut(&out)
			cmd.SetErr(&errBuf)
			cmd.SetArgs([]string{"-o", format})
			require.NoError(t, cmd.Execute())
			if format == "plain" {
				require.True(t, streamed)
				require.Contains(t, out.String(), "brew output line")
				require.Contains(t, out.String(), "Homebrew")
			} else {
				require.False(t, streamed)
				var res service.UpdateResult
				require.NoError(t, json.Unmarshal(out.Bytes(), &res))
				require.Equal(t, "updated", res.Status)
				require.Equal(t, service.UpdateMethodHomebrew, res.Method)
			}
		}
	})

	t.Run("network error returns exitCodeNetwork", func(t *testing.T) {
		exe := filepath.Join(t.TempDir(), "mihosh")
		require.NoError(t, os.WriteFile(exe, []byte("bin"), 0755))
		cmd := newUpdateCommandWithService(func() *service.UpdateService {
			return service.NewUpdateService().
				SetTargets("v2.0.0", "linux", "amd64", exe).
				SetHandlers(func(context.Context, string, string, string, string) (*model.UpdateInfo, error) {
					return nil, errors.New("request failed: network request failed")
				}, nil, nil, nil, nil)
		})
		err := cmd.Execute()
		require.Error(t, err)
		require.Equal(t, exitCodeNetwork, exitCodeForError(err))
	})
}
