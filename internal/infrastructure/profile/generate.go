package profile

// generate.go — 订阅配置生成与原子写入；备份和激活由调用方编排。

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/fsutil"
	"gopkg.in/yaml.v3"
)

// 托管字段列表：merge.yaml 中显式覆写时优先使用覆写值，未覆写时保留现有 mihomo 配置中的对应字段
var managedFields = []string{
	"external-controller",
	"secret",
	"mixed-port",
	"allow-lan",
	"log-level",
}

// readManagedFieldsFromFile 从现有配置文件读取托管字段
func readManagedFieldsFromFile(path string) (map[string]*yaml.Node, error) {
	managed := make(map[string]*yaml.Node)
	if path == "" {
		return managed, nil
	}

	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return managed, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取现有 mihomo 配置失败: %w", err)
	}
	if len(trimSpaceBytes(data)) == 0 {
		return managed, nil
	}

	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("解析现有 mihomo 配置失败: %w", err)
	}

	mapping := topLevelMapping(&root)
	if mapping == nil {
		return managed, nil
	}

	for _, field := range managedFields {
		if val := findMappingValue(mapping, field); val != nil {
			managed[field] = deepCopyNode(val)
		}
	}

	return managed, nil
}

// injectManagedFields 向最终配置写回托管字段。
// 这些字段由设置页托管，只要当前 O 中存在，就应始终覆盖 S/M 生成结果。
func injectManagedFields(final *yaml.Node, managed map[string]*yaml.Node) {
	for _, field := range managedFields {
		if val, ok := managed[field]; ok {
			setMappingField(final, field, val)
		}
	}
}

// Generate 合并 raw 与 merge，返回最终 yaml.Node。
// merge 为 nil 时直接返回 raw（深拷贝）。
func Generate(raw, merge *yaml.Node) (*yaml.Node, error) {
	return ApplyMerge(raw, merge)
}

// GenerateWithPreserve 合并 raw 与 merge，同时保留现有配置文件中未被 merge 显式覆写的托管字段。
// managedPath 为现有 mihomo 配置文件路径。
func GenerateWithPreserve(raw, merge *yaml.Node, managedPath string) (*yaml.Node, error) {
	final, err := ApplyMerge(raw, merge)
	if err != nil {
		return nil, err
	}

	managed, err := readManagedFieldsFromFile(managedPath)
	if err != nil {
		return nil, err
	}
	for _, field := range explicitManagedFields(merge) {
		delete(managed, field)
	}
	if len(managed) > 0 {
		injectManagedFields(final, managed)
	}

	return final, nil
}

func explicitManagedFields(merge *yaml.Node) []string {
	if merge == nil {
		return nil
	}
	root := topLevelMapping(merge)
	if root == nil {
		return nil
	}
	var fields []string
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Kind != yaml.ScalarNode || root.Content[i+1].ShortTag() == "!!null" {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(root.Content[i].Value))
		for _, field := range managedFields {
			if key == field {
				fields = append(fields, field)
			}
		}
	}
	return fields
}

func combineMergeNodes(globalMerge, profileMerge *yaml.Node) (*yaml.Node, error) {
	switch {
	case globalMerge == nil:
		return profileMerge, nil
	case profileMerge == nil:
		return globalMerge, nil
	default:
		return ApplyMerge(globalMerge, profileMerge)
	}
}

// GenerateOverrideConfig uses the selected source and falls back to the current
// file for the controller identity. Cleared fields fall through to the source.
func GenerateOverrideConfig(selected Profile, path string, cleared []string, managed bool) ([]byte, error) {
	mergeBytes, err := ReadMerge()
	if err != nil {
		return nil, err
	}
	return GenerateOverrideConfigWithMerge(selected, path, mergeBytes, cleared, managed)
}

// GenerateOverrideConfigWithMerge generates candidate config bytes using mergeBytes
// without requiring merge.yaml to be written first.
func GenerateOverrideConfigWithMerge(selected Profile, path string, mergeBytes []byte, cleared []string, managed bool) ([]byte, error) {
	return generateOverrideConfig(selected, path, mergeBytes, cleared, managed, nil, nil, false)
}

// GenerateOverrideConfigWithChains generates candidate config bytes using nextChains
// without requiring chain-edits.yaml to be written first. When uid is empty (standalone
// local config without raw.yaml), previousChains dialer-proxy assignments are reverted first.
func GenerateOverrideConfigWithChains(selected Profile, path string, mergeBytes []byte, managed bool, previousChains, nextChains ChainEdits) ([]byte, error) {
	return generateOverrideConfig(selected, path, mergeBytes, nil, managed, &previousChains, &nextChains, true)
}

func generateOverrideConfig(selected Profile, path string, mergeBytes []byte, cleared []string, managed bool, previousChains, nextChains *ChainEdits, strictChains bool) ([]byte, error) {
	raw := &yaml.Node{}
	var err error
	if selected.UID != "" {
		raw, err = ReadRawForProfile(selected)
		if err != nil {
			return nil, err
		}
	} else {
		source, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if len(trimSpaceBytes(source)) > 0 {
			if err = yaml.Unmarshal(source, raw); err != nil {
				return nil, fmt.Errorf("解析配置源文件失败: %w", err)
			}
		}
	}
	var standaloneBaseline map[string]overrideBaselineField
	if selected.UID == "" && len(cleared) > 0 {
		standaloneBaseline, err = restoreStandaloneOverrides(raw, path, cleared)
		if err != nil {
			return nil, err
		}
	}
	if selected.UID == "" && previousChains != nil {
		if err = revertChainDialers(topLevelMapping(raw), *previousChains); err != nil {
			return nil, err
		}
	}
	var merge *yaml.Node
	if len(trimSpaceBytes(mergeBytes)) > 0 {
		if merge, err = parseReadableMerge(mergeBytes); err != nil {
			return nil, fmt.Errorf("解析覆写配置失败: %w", err)
		}
	}
	var profileMerge *yaml.Node
	if selected.UID != "" {
		if pmBytes, pmErr := ReadProfileMerge(selected.UID); pmErr != nil {
			return nil, fmt.Errorf("读取订阅独立覆写失败: %w", pmErr)
		} else if len(trimSpaceBytes(pmBytes)) > 0 {
			if profileMerge, err = parseReadableMerge(pmBytes); err != nil {
				return nil, fmt.Errorf("解析订阅独立覆写失败: %w", err)
			}
		}
	}
	combinedMerge, err := combineMergeNodes(merge, profileMerge)
	if err != nil {
		return nil, fmt.Errorf("合并双层覆写失败: %w", err)
	}
	// The runtime already contains edits, unless native rules replace its list.
	replay := selected.UID != "" || findMappingValue(topLevelMapping(combinedMerge), "rules") != nil
	final, err := applyProfileMergeWithChains(raw, combinedMerge, replay, nextChains, strictChains)
	if err != nil {
		return nil, err
	}
	fields, err := readManagedFieldsFromFile(path)
	if err != nil {
		return nil, err
	}
	delete(fields, "log-level")
	delete(fields, "allow-lan")
	for _, field := range cleared {
		if _, restored := standaloneBaseline[field]; restored {
			delete(fields, field)
		}
	}
	if managed && selected.UID != "" {
		if fields == nil {
			fields = make(map[string]*yaml.Node)
		}
		fields["allow-lan"] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"}
	}
	for _, field := range explicitManagedFields(combinedMerge) {
		delete(fields, field)
	}
	injectManagedFields(final, fields)
	return marshalNode(final)
}

// GenerateYAMLWithPreserve 合并并序列化为 2 空格缩进的 YAML 字节，同时保留现有配置中的托管字段。
func GenerateYAMLWithPreserve(raw, merge *yaml.Node, managedPath string) ([]byte, error) {
	final, err := GenerateWithPreserve(raw, merge, managedPath)
	if err != nil {
		return nil, err
	}
	return marshalNode(final)
}

// marshalNode 以 2 空格缩进序列化 yaml.Node（与 config.marshalYAML 一致）。
func marshalNode(n *yaml.Node) ([]byte, error) {
	// 包一层 DocumentNode 以保证 encoder 正确输出顶层。
	doc := &yaml.Node{Kind: yaml.DocumentNode}
	if n != nil {
		doc.Content = []*yaml.Node{n}
	}
	out, err := fsutil.MarshalYAMLIndent2(doc)
	if err != nil {
		return nil, fmt.Errorf("序列化配置失败: %w", err)
	}
	return out, nil
}

// WriteFinal 原子写入最终配置到 targetPath（覆盖，保留符号链接目标与现有权限，自动创建父目录）。
func WriteFinal(targetPath string, data []byte) error {
	if targetPath == "" {
		return fmt.Errorf("目标配置路径为空")
	}
	return fsutil.WriteFileAtomic(targetPath, data, fsutil.WriteOptions{
		Perm:          0600,
		DirPerm:       0755,
		EnsureDir:     true,
		PreserveMode:  true,
		FollowSymlink: true,
		TempPattern:   ".mihosh-profile-*",
	})
}

// GeneratedConfig 包含有效配置和已降级忽略的覆写警告。
type GeneratedConfig struct {
	Data     []byte
	MergeErr error
}

// GenerateForUID 读取并生成订阅配置，不写入目标文件。
// managedPath 为空时不保留当前配置字段；致命错误与覆写警告分别返回。
func GenerateForUID(uid, managedPath string) (GeneratedConfig, error) {
	raw, err := ReadRaw(uid)
	if err != nil {
		return GeneratedConfig{}, err
	}
	return generateFromSnapshotWithProfile(uid, raw, managedPath, nil, false)
}

// GenerateSourcePreview merges the exact source bytes shown in the file viewer.
func GenerateSourcePreview(source []byte) (GeneratedConfig, error) {
	return GenerateSourcePreviewForUID("", source)
}

// GenerateSourcePreviewForUID merges the exact source bytes using global and per-subscription merge.yaml.
func GenerateSourcePreviewForUID(uid string, source []byte) (GeneratedConfig, error) {
	var raw yaml.Node
	if err := yaml.Unmarshal(source, &raw); err != nil {
		return GeneratedConfig{}, err
	}
	generated, err := GenerateFromSnapshotForUID(uid, &raw, "", nil, false)
	generated.Data = readableYAMLUnicode(generated.Data)
	return generated, err
}

// GenerateFromSnapshot applies overrides to the snapshot selected by the caller.
func GenerateFromSnapshot(raw *yaml.Node, managedPath string, cleared []string, managed bool) (GeneratedConfig, error) {
	return generateFromSnapshotWithProfile("", raw, managedPath, cleared, managed)
}

// GenerateFromSnapshotForUID applies global and per-subscription overrides to the snapshot selected by the caller.
func GenerateFromSnapshotForUID(uid string, raw *yaml.Node, managedPath string, cleared []string, managed bool) (GeneratedConfig, error) {
	return generateFromSnapshotWithProfile(uid, raw, managedPath, cleared, managed)
}

func generateFromSnapshotWithProfile(uid string, raw *yaml.Node, managedPath string, cleared []string, managed bool) (GeneratedConfig, error) {
	merge, mergeErr := ReadMergeNode()
	if mergeErr != nil {
		merge = nil // 降级：忽略覆写
	}
	if uid != "" {
		if profileMerge, err := ReadProfileMergeNode(uid); err != nil {
			if mergeErr == nil {
				mergeErr = err
			}
		} else if profileMerge != nil {
			if combined, combErr := combineMergeNodes(merge, profileMerge); combErr != nil {
				if mergeErr == nil {
					mergeErr = combErr
				}
			} else {
				merge = combined
			}
		}
	}
	final, err := applyProfileMerge(raw, merge, true)
	if err != nil {
		return GeneratedConfig{}, err
	}
	fields, err := readManagedFieldsFromFile(managedPath)
	if err != nil {
		return GeneratedConfig{}, err
	}
	for _, key := range cleared {
		if key == "allow-lan" || key == "log-level" {
			delete(fields, key)
		}
	}
	if managed && slices.Contains(cleared, "allow-lan") {
		if fields == nil {
			fields = make(map[string]*yaml.Node)
		}
		fields["allow-lan"] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"}
	}
	for _, field := range explicitManagedFields(merge) {
		delete(fields, field)
	}
	if len(fields) > 0 {
		injectManagedFields(final, fields)
	}
	data, err := marshalNode(final)
	if err != nil {
		return GeneratedConfig{}, err
	}
	return GeneratedConfig{Data: data, MergeErr: mergeErr}, nil
}
