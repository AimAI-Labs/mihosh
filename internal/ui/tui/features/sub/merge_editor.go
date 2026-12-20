package sub

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/AimAI-Labs/mihosh/pkg/utils"
	tea "github.com/charmbracelet/bubbletea"
)

func (s State) openMergeExternalEditor() (State, tea.Cmd) {
	return s.openMergeExternalEditorFor("")
}

func (s State) openMergeExternalEditorFor(targetUID string) (State, tea.Cmd) {
	command := utils.SplitEditorCommand(utils.ResolveEditor())
	if len(command) == 0 {
		return s, func() tea.Msg {
			return messages.MergeEditFinishedMsg{UID: targetUID, Err: errors.New(i18n.T("sub.merge_editor.no_editor"))}
		}
	}
	cmd := &mergeEditor{command: command, activeUID: s.activeUID, targetUID: targetUID}
	return s, tea.Exec(cmd, func(err error) tea.Msg {
		return messages.MergeEditFinishedMsg{UID: cmd.targetUID, Err: err, Changed: cmd.changed, ClearedOverrides: cmd.cleared}
	})
}

type mergeEditor struct {
	command        []string
	activeUID      string
	targetUID      string
	changed        bool
	cleared        []string
	stdin          io.Reader
	stdout, stderr io.Writer
}

func (e *mergeEditor) SetStdin(r io.Reader)  { e.stdin = r }
func (e *mergeEditor) SetStdout(w io.Writer) { e.stdout = w }
func (e *mergeEditor) SetStderr(w io.Writer) { e.stderr = w }

func (e *mergeEditor) read() ([]byte, error) {
	if e.targetUID != "" {
		return service.ReadProfileMerge(e.targetUID)
	}
	return service.ReadMerge()
}

func (e *mergeEditor) write(data []byte) error {
	if e.targetUID != "" {
		return service.WriteProfileMerge(e.targetUID, data)
	}
	return service.WriteMerge(data)
}

func (e *mergeEditor) Run() error {
	e.changed, e.cleared = false, nil
	original, err := e.read()
	if err != nil {
		return err
	}
	draft := original
	if e.targetUID == "" {
		normalized, draftErr := service.NormalizeMergeDraft(original, e.activeUID)
		if draftErr == nil {
			// Open the original when normalization fails so the user can repair it manually.
			draft = normalized
		}
	}
	dir, err := os.MkdirTemp("", "mihosh-merge-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "merge.yaml")
	if err := os.WriteFile(path, draft, 0600); err != nil {
		return err
	}
	args := append(append([]string{}, e.command[1:]...), path)
	cmd := exec.Command(e.command[0], args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = e.stdin, e.stdout, e.stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	updated, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if bytes.Equal(draft, updated) || bytes.Equal(original, updated) {
		return nil
	}
	current, err := e.read()
	if err != nil {
		return err
	}
	if !bytes.Equal(current, original) {
		return errors.New(i18n.T("sub.merge_editor.changed"))
	}
	before, _ := service.ReadMihomoOverridesFrom(original)
	after, err := service.ReadMihomoOverridesFrom(updated)
	if err != nil {
		return err
	}
	if err := e.write(updated); err != nil {
		return err
	}
	e.changed = true
	e.cleared = service.ClearedOverrideKeys(before, after)
	return nil
}
