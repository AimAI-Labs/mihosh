package service

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	"gopkg.in/yaml.v3"
)

type mergeMutation struct {
	overrides  map[string]string
	rule       *profile.RuleEdit
	chain      *profile.ProxyChain
	snapshotID *string
}

type preparedMerge struct {
	data       []byte
	before     map[string]string
	overrides  map[string]string
	cleared    []string
	candidate  []byte
	rulePath   string
	ruleEdits  *profileFileRecovery
	chainPath  string
	chainEdits *profileFileRecovery
}

func (change mergeMutation) prepare(old []byte, selected profile.Profile, path string, managed bool) (preparedMerge, error) {
	var next preparedMerge
	if change.rule != nil {
		return change.prepareRuleEdit(old, selected, path, managed)
	}
	if change.chain != nil {
		return change.prepareChainEdit(old, selected, path, managed)
	}
	if change.snapshotID != nil {
		data, err := profile.ReadSnapshot(profile.SnapshotMerge, "", *change.snapshotID)
		if err != nil {
			return next, err
		}
		if err := profile.ValidateMergeWrite(data); err != nil {
			return next, err
		}
		before, _ := profile.ReadMihomoOverridesFrom(old)
		after, err := profile.ReadMihomoOverridesFrom(data)
		if err != nil {
			return next, err
		}
		return preparedMerge{data: data, before: before, overrides: after, cleared: profile.ClearedOverrideKeys(before, after)}, nil
	}
	native, err := profile.NormalizeLegacyMerge(old, selected.UID, func() (string, error) {
		if path == "" {
			return "", os.ErrNotExist
		}
		return path, nil
	})
	if err != nil {
		return next, err
	}
	before, err := profile.ReadMihomoOverridesFrom(native)
	if err != nil {
		return next, err
	}
	next.before = before
	next.cleared = profile.ClearedOverrideKeys(before, change.overrides)
	next.data, err = profile.EncodeMihomoOverrides(native, change.overrides)
	if err != nil {
		return next, err
	}
	next.overrides, err = profile.ReadMihomoOverridesFrom(next.data)
	if err == nil {
		err = profile.PreserveLegacyRuleEdits(old)
	}
	return next, err
}

func (change mergeMutation) prepareRuleEdit(merge []byte, selected profile.Profile, path string, managed bool) (preparedMerge, error) {
	var next preparedMerge
	effective, err := readRuleEditBase(selected, path, merge, managed)
	if err != nil {
		return next, err
	}
	next.candidate, err = profile.ApplyRuleEditToYAML(effective, *change.rule)
	if err != nil {
		return next, err
	}
	edit := *change.rule
	if selected.UID != "" && path != "" && edit.Match != "" && edit.Rule != "" {
		base, err := profile.GenerateOverrideConfigWithMerge(selected, path, merge, nil, managed)
		if err != nil {
			return next, err
		}
		if _, err := profile.ApplyRuleEditToYAML(base, edit); errors.Is(err, profile.ErrRuleEditTarget) {
			// An older runtime-only rule needs an addition to survive reactivation.
			edit.Match = ""
		} else if err != nil {
			return next, err
		}
	}
	next.rulePath, err = profile.RuleEditsPath()
	if err != nil {
		return next, err
	}
	previous, existed, err := readOptionalFile(next.rulePath)
	if err != nil {
		return next, err
	}
	edits, err := profile.DecodeRuleEdits(previous)
	if err != nil {
		return next, err
	}
	edits.Edits = append(edits.Edits, edit)
	next.data, err = yaml.Marshal(edits)
	if err != nil {
		return next, err
	}
	next.ruleEdits = &profileFileRecovery{Data: previous, Existed: existed}
	next.overrides, err = profile.ReadMihomoOverridesFrom(merge)
	return next, err
}

func (change mergeMutation) prepareChainEdit(merge []byte, selected profile.Profile, path string, managed bool) (preparedMerge, error) {
	var next preparedMerge
	var err error
	next.chainPath, err = profile.ChainEditsPath()
	if err != nil {
		return next, err
	}
	previous, existed, err := readOptionalFile(next.chainPath)
	if err != nil {
		return next, err
	}
	prevEdits, err := profile.DecodeChainEdits(previous)
	if err != nil {
		return next, err
	}
	nextEdits, err := profile.DecodeChainEdits(previous)
	if err != nil {
		return next, err
	}
	if err = nextEdits.SetGroupChain(*change.chain); err != nil {
		return next, err
	}
	next.candidate, err = profile.GenerateOverrideConfigWithChains(selected, path, merge, managed, prevEdits, nextEdits)
	if err != nil {
		return next, err
	}
	next.data, err = profile.EncodeChainEdits(nextEdits)
	if err != nil {
		return next, err
	}
	next.chainEdits = &profileFileRecovery{Data: previous, Existed: existed}
	next.overrides, err = profile.ReadMihomoOverridesFrom(merge)
	return next, err
}

func (next preparedMerge) write() error {
	if next.ruleEdits != nil {
		if err := os.MkdirAll(filepath.Dir(next.rulePath), 0700); err != nil {
			return err
		}
		return privateWrite(next.rulePath, next.data)
	}
	if next.chainEdits != nil {
		if err := os.MkdirAll(filepath.Dir(next.chainPath), 0700); err != nil {
			return err
		}
		return privateWrite(next.chainPath, next.data)
	}
	return profile.WriteMerge(next.data)
}

func (next preparedMerge) restore(mergePath string, mergeExisted bool, oldMerge []byte) error {
	if restore := next.ruleEdits; restore != nil {
		return restoreMergeFile(next.rulePath, restore.Existed, restore.Data)
	}
	if restore := next.chainEdits; restore != nil {
		return restoreMergeFile(next.chainPath, restore.Existed, restore.Data)
	}
	return restoreMergeFile(mergePath, mergeExisted, oldMerge)
}

func (next preparedMerge) generate(selected profile.Profile, path string, managed bool) ([]byte, error) {
	if next.candidate != nil {
		return next.candidate, nil
	}
	if selected.UID == "" && path != "" {
		if err := profile.RememberStandaloneOverrides(path, next.before, next.overrides); err != nil {
			return nil, err
		}
	}
	return profile.GenerateOverrideConfigWithMerge(selected, path, next.data, next.cleared, managed)
}

func readRuleEditBase(selected profile.Profile, path string, old []byte, managed bool) ([]byte, error) {
	if path != "" {
		// Keep runtime-only rules when editing a rule displayed by the local core.
		effective, err := os.ReadFile(path)
		if err == nil {
			if selected.UID != "" {
				if err := profile.VerifyRawSource(selected); errors.Is(err, profile.ErrStaleRaw) {
					return nil, err
				}
			}
			return effective, nil
		}
		if !os.IsNotExist(err) || selected.UID == "" {
			return nil, err
		}
	}
	return profile.GenerateOverrideConfigWithMerge(selected, path, old, nil, managed)
}

func (change mergeMutation) controlRequest() coreControlRequest {
	if change.rule != nil {
		return coreControlRequest{Action: "rule-edit", RuleEdit: change.rule}
	}
	if change.chain != nil {
		return coreControlRequest{Action: "chain-edit", ChainEdit: change.chain}
	}
	if change.snapshotID != nil {
		return coreControlRequest{Action: "merge-snapshot", Version: *change.snapshotID}
	}
	return coreControlRequest{Action: "overrides", Overrides: change.overrides}
}

var ErrRemoteRuleEditRequiresSubscription = errors.New("a remote controller needs an active subscription to apply rule edits")
var ErrRemoteChainEditRequiresSubscription = errors.New("a remote controller needs an active subscription to apply proxy chains")
