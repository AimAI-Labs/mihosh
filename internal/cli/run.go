package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"syscall"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/spf13/cobra"
)

type runExitError struct {
	code int
	err  error
}

func (e *runExitError) Error() string { return e.err.Error() }
func (e *runExitError) Unwrap() error { return e.err }

func newRunCommand() *cobra.Command {
	var proxyOverride string
	var groupFlag string
	var nodeFlag string

	cmd := &cobra.Command{
		Use:  "run [flags] -- <command> [args...]",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
			}

			proxyAddr := strings.TrimSpace(proxyOverride)
			var client *service.Client
			if strings.TrimSpace(nodeFlag) != "" || (proxyAddr == "" && strings.TrimSpace(controllerFlag) != "") {
				client, err = loadClientWithError(cfg)
				if err != nil {
					return wrapParameterError(err)
				}
			}

			if proxyAddr == "" {
				if strings.TrimSpace(controllerFlag) != "" {
					ep, err := resolveCommandEndpoint(cfg, client)
					if err != nil {
						return err
					}
					proxyAddr = service.EndpointProxyURL(ep)
					if proxyAddr == "" {
						return wrapParameterError(fmt.Errorf("%s", i18n.T("cli.proxy.empty_address")))
					}
				} else {
					proxyAddr, err = configuredProxyAddress()
					if err != nil {
						return err
					}
				}
			} else {
				parsed, err := service.NormalizeProxyURL(proxyAddr)
				if err != nil {
					return wrapParameterError(fmt.Errorf("%s", i18n.Tf("cli.proxy.invalid_address", proxyAddr)))
				}
				proxyAddr = parsed.String()
			}

			if strings.TrimSpace(nodeFlag) != "" {
				targetGroup, prevNode, err := resolveRunSelectorGroup(client, groupFlag)
				if err != nil {
					return wrapNetworkError(err)
				}
				if err := client.SelectProxy(targetGroup, strings.TrimSpace(nodeFlag)); err != nil {
					return wrapNetworkError(err)
				}
				if prevNode != "" && prevNode != strings.TrimSpace(nodeFlag) {
					defer func() {
						_ = client.SelectProxy(targetGroup, prevNode)
					}()
				}
			}

			child := exec.Command(args[0], args[1:]...)
			child.Env = buildRunEnv(os.Environ(), proxyAddr, service.EffectiveProxyBypassString(cfg))
			if in := cmd.InOrStdin(); in != nil {
				child.Stdin = in
			} else {
				child.Stdin = os.Stdin
			}
			child.Stdout = cmd.OutOrStdout()
			child.Stderr = cmd.ErrOrStderr()
			sigCh := make(chan os.Signal, 4)
			signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
			defer signal.Stop(sigCh)

			if err := child.Start(); err != nil {
				return err
			}
			done := make(chan struct{})
			var sigWG sync.WaitGroup
			sigWG.Add(1)
			go func() {
				defer sigWG.Done()
				for {
					select {
					case <-done:
						return
					case sig := <-sigCh:
						if child.Process != nil {
							if err := child.Process.Signal(sig); err != nil && runtime.GOOS == "windows" && sig != os.Interrupt {
								_ = child.Process.Kill()
							}
						}
					}
				}
			}()
			waitErr := child.Wait()
			close(done)
			sigWG.Wait()
			if waitErr != nil {
				var exitErr *exec.ExitError
				if errors.As(waitErr, &exitErr) {
					return &runExitError{code: exitErr.ExitCode(), err: waitErr}
				}
				return waitErr
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&proxyOverride, "proxy", "", "")
	cmd.Flags().StringVar(&groupFlag, "group", "", "")
	cmd.Flags().StringVar(&nodeFlag, "node", "", "")
	cmd.Flags().SetInterspersed(false)
	return cmd
}

func resolveRunSelectorGroup(client *service.Client, preferredGroup string) (groupName, previousNow string, err error) {
	proxies, err := client.GetProxies()
	if err != nil {
		return "", "", err
	}
	if name := strings.TrimSpace(preferredGroup); name != "" {
		p, ok := proxies[name]
		if !ok {
			return "", "", fmt.Errorf("policy group %q not found", name)
		}
		return name, p.Now, nil
	}
	for _, candidate := range []string{"Proxy", "Proxies", "PROXIES", "GLOBAL"} {
		if p, ok := proxies[candidate]; ok && len(p.All) > 0 {
			return candidate, p.Now, nil
		}
	}
	for name, p := range proxies {
		if len(p.All) > 0 && p.Type == "Selector" {
			return name, p.Now, nil
		}
	}
	return "", "", fmt.Errorf("no selectable proxy group found")
}

func buildRunEnv(base []string, proxyAddr, bypass string) []string {
	overrides := map[string]string{
		"HTTP_PROXY":  proxyAddr,
		"HTTPS_PROXY": proxyAddr,
		"ALL_PROXY":   proxyAddr,
		"http_proxy":  proxyAddr,
		"https_proxy": proxyAddr,
		"all_proxy":   proxyAddr,
		"NO_PROXY":    bypass,
		"no_proxy":    bypass,
	}
	out := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		k, _, _ := strings.Cut(entry, "=")
		if _, replaced := overrides[k]; replaced {
			continue
		}
		out = append(out, entry)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}
