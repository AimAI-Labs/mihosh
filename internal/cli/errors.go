package cli

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/pflag"
)

const (
	exitCodeOK        = 0
	exitCodeGeneral   = 1
	exitCodeParameter = 2
	exitCodeConfig    = 3
	exitCodeNetwork   = 4
)

type commandErrorKind int

const (
	commandErrorGeneral commandErrorKind = iota
	commandErrorParameter
	commandErrorConfig
	commandErrorNetwork
)

type commandError struct {
	kind commandErrorKind
	err  error
}

func (e *commandError) Error() string {
	return e.err.Error()
}

func (e *commandError) Unwrap() error {
	return e.err
}

func wrapParameterError(err error) error {
	if err == nil {
		return nil
	}
	return &commandError{kind: commandErrorParameter, err: err}
}

func wrapConfigError(err error) error {
	if err == nil {
		return nil
	}
	return &commandError{kind: commandErrorConfig, err: err}
}

func wrapNetworkError(err error) error {
	if err == nil {
		return nil
	}
	return &commandError{kind: commandErrorNetwork, err: err}
}

func exitCodeForError(err error) int {
	var runErr *runExitError
	if errors.As(err, &runErr) && runErr.code != 0 {
		return runErr.code
	}
	switch inferErrorKind(err) {
	case commandErrorParameter:
		return exitCodeParameter
	case commandErrorConfig:
		return exitCodeConfig
	case commandErrorNetwork:
		return exitCodeNetwork
	default:
		return exitCodeGeneral
	}
}

func renderCommandError(err error) string {
	detail := strings.TrimSpace(err.Error())
	errorStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("160")).Bold(true)
	hintStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("240"))

	switch inferErrorKind(err) {
	case commandErrorParameter:
		return fmt.Sprintf("%s %s\n%s", errorStyle.Render(i18n.T("cli.errors.param_error")), detail, hintStyle.Render(i18n.T("cli.errors.param_hint")))
	case commandErrorConfig:
		return fmt.Sprintf("%s %s\n%s", errorStyle.Render(i18n.T("cli.errors.config_error")), detail, hintStyle.Render(i18n.T("cli.errors.config_hint")))
	case commandErrorNetwork:
		return fmt.Sprintf("%s %s\n%s", errorStyle.Render(i18n.T("cli.errors.network_error")), detail, hintStyle.Render(i18n.T("cli.errors.network_hint")))
	default:
		return fmt.Sprintf("%s %s", errorStyle.Render(i18n.T("cli.errors.general_error")), detail)
	}
}

func inferErrorKind(err error) commandErrorKind {
	if err == nil {
		return commandErrorGeneral
	}

	var typed *commandError
	if errors.As(err, &typed) {
		return typed.kind
	}

	if isLikelyParameterError(err) {
		return commandErrorParameter
	}
	if isLikelyNetworkError(err) {
		return commandErrorNetwork
	}

	return commandErrorGeneral
}

func isLikelyParameterError(err error) bool {
	if errors.Is(err, service.ErrInvalidConfigValue) {
		return true
	}
	var invalidFormat invalidOutputFormat
	if errors.As(err, &invalidFormat) {
		return true
	}
	var notExistErr *pflag.NotExistError
	var valueReqErr *pflag.ValueRequiredError
	var invalidValErr *pflag.InvalidValueError
	var invalidSynErr *pflag.InvalidSyntaxError
	if errors.As(err, &notExistErr) || errors.As(err, &valueReqErr) || errors.As(err, &invalidValErr) || errors.As(err, &invalidSynErr) {
		return true
	}
	msg := strings.ToLower(strings.TrimSpace(err.Error()))
	needles := []string{
		"unknown command",
		"unknown flag",
		"unknown shorthand flag",
		"bad flag syntax",
		"flag needs an argument",
		"accepts ",
		"requires at least",
		"requires at most",
		"requires exactly",
		"invalid argument",
		"unsupported output format",
	}
	for _, needle := range needles {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func isLikelyNetworkError(err error) bool {
	var apiErr *api.APIError
	if errors.As(err, &apiErr) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}

	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return true
	}

	msg := strings.ToLower(strings.TrimSpace(err.Error()))
	needles := []string{
		"connection refused",
		"no such host",
		"i/o timeout",
		"context deadline exceeded",
		"api request failed",
	}
	for _, needle := range needles {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}
