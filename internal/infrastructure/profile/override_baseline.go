package profile

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

type overrideBaselineField struct {
	Value yaml.Node `yaml:"value,omitempty"`
}

// RememberStandaloneOverrides records the five managed fields before a new
// override changes them. Other fields continue to come from the live file.
func RememberStandaloneOverrides(path string, before, after map[string]string) error {
	if len(after) == 0 {
		return nil
	}
	store, err := standaloneBaselinePath(path)
	if err != nil {
		return err
	}
	baseline, err := readOverrideBaseline(store)
	if err != nil {
		return err
	}
	var current map[string]*yaml.Node
	changed := false
	for _, field := range managedFields {
		if after[field] == "" {
			continue
		}
		_, recorded := baseline[field]
		if before[field] != "" && recorded {
			continue
		}
		if current == nil {
			current, err = readManagedFieldsFromFile(path)
			if err != nil {
				return err
			}
		}
		value := current[field]
		if value != nil && value.Kind == yaml.AliasNode {
			value = deepCopyNode(value.Alias)
		}
		original := overrideBaselineField{}
		if value != nil {
			original.Value = *value
		}
		baseline[field] = original
		changed = true
	}
	if !changed {
		return nil
	}
	data, err := yaml.Marshal(baseline)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(store), 0700); err != nil {
		return err
	}
	return atomicWrite(store, data, 0600)
}

func standaloneBaselinePath(path string) (string, error) {
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	canonical, err = filepath.Abs(canonical)
	if err != nil {
		return "", err
	}
	dir, err := mihoshConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config-backups", "override-baselines", fmt.Sprintf("%x.yaml", sha256.Sum256([]byte(canonical)))), nil
}

func readOverrideBaseline(path string) (map[string]overrideBaselineField, error) {
	fields := make(map[string]overrideBaselineField)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return fields, nil
	}
	if err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(data, &fields); err != nil || fields == nil {
		return nil, fmt.Errorf("invalid standalone override baseline")
	}
	return fields, nil
}

func restoreStandaloneOverrides(raw *yaml.Node, path string, cleared []string) (map[string]overrideBaselineField, error) {
	store, err := standaloneBaselinePath(path)
	if err != nil {
		return nil, err
	}
	baseline, err := readOverrideBaseline(store)
	if err != nil {
		return nil, err
	}
	root := topLevelMapping(raw)
	if root == nil {
		return nil, nil
	}
	for _, field := range cleared {
		if original, ok := baseline[field]; ok {
			if original.Value.Kind != 0 {
				setMappingField(root, field, &original.Value)
			} else {
				removeOverride(root, field)
			}
		}
	}
	return baseline, nil
}
