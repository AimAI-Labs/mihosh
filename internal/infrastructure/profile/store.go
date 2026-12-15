package profile

// store.go — 订阅的磁盘读写。
//
// 布局（相对 mihosh 配置目录 ~/.mihosh）：
//   raw/<uid>/raw.yaml         订阅原始配置快照（旧路径 profiles/<uid>/raw.yaml 仍可读写）
//   merge.yaml                 全局覆写 YAML（TUI 编辑器写入）
//
// 元数据（Profile 列表）不在此处持久化，由 mihosh config 包管理（存 config.yaml
// 的 subs/active_sub 字段）。本包只读写 raw/merge 内容文件。
//
// 所有写入均原子（临时文件 + Rename），与 config.atomicWriteFile 风格一致。

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/fsutil"
	"gopkg.in/yaml.v3"
)

// ErrRawNotFound 表示某订阅尚未拉取（raw.yaml 不存在）。
var ErrRawNotFound = errors.New("订阅尚未拉取，请先更新")

func RawDirectory() (string, error) {
	root, err := mihoshConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "raw"), nil
}

func rawStoragePath(uid string) (string, error) {
	// filepath.IsLocal also anchors the value for CodeQL's path-injection query,
	// which does not model the equivalent filepath.Base check.
	if !filepath.IsLocal(uid) {
		return "", errors.New("invalid profile ID")
	}
	if uid == "." || strings.ContainsAny(uid, `/\`) {
		return "", errors.New("invalid profile ID")
	}
	root, err := mihoshConfigDir()
	if err != nil {
		return "", err
	}
	legacy := filepath.Join(root, "profiles", uid, "raw.yaml")
	if _, err := os.Lstat(legacy); err == nil {
		return legacy, nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	return filepath.Join(root, "raw", uid, "raw.yaml"), nil
}

// RawPath 返回某订阅 raw.yaml 的完整路径（不保证文件存在）。
func RawPath(uid string) (string, error) {
	path, err := rawStoragePath(uid)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", fmt.Errorf("创建订阅目录失败: %w", err)
	}
	return path, nil
}

// ReserveRawPath creates the directory for a new subscription without reusing
// an existing data or legacy profile directory.
func ReserveRawPath(uid string) (string, error) {
	path, err := rawStoragePath(uid)
	if err != nil {
		return "", err
	}
	root, err := mihoshConfigDir()
	if err != nil {
		return "", err
	}
	for _, previous := range []string{filepath.Join(root, "profiles", uid), filepath.Join(root, "history", "raw", uid)} {
		if _, err := os.Lstat(previous); err == nil {
			return "", os.ErrExist
		} else if !os.IsNotExist(err) {
			return "", err
		}
	}
	if err := os.MkdirAll(filepath.Dir(filepath.Dir(path)), 0700); err != nil {
		return "", err
	}
	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
		return "", err
	}
	return path, nil
}

// MergePath 返回全局 merge.yaml 的完整路径。
func MergePath() (string, error) {
	root, err := mihoshConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "merge.yaml"), nil
}

// ProfileMergePath returns the per-subscription override YAML path (<profile-dir>/merge.yaml).
func ProfileMergePath(uid string) (string, error) {
	rawPath, err := rawStoragePath(uid)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(rawPath), "merge.yaml"), nil
}

// ReadProfileMerge reads a subscription's optional merge.yaml, returning nil, nil when absent.
func ReadProfileMerge(uid string) ([]byte, error) {
	path, err := ProfileMergePath(uid)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return data, nil
}

// ReadProfileMergeNode parses a subscription's optional merge.yaml into a yaml.Node.
func ReadProfileMergeNode(uid string) (*yaml.Node, error) {
	data, err := ReadProfileMerge(uid)
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return nil, err
	}
	return parseReadableMerge(data)
}

// WriteProfileMerge validates and atomically writes (or removes when empty) a subscription's merge.yaml.
func WriteProfileMerge(uid string, content []byte) error {
	path, err := ProfileMergePath(uid)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(content)) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if _, err := parseReadableMerge(content); err != nil {
		return err
	}
	return atomicWrite(path, content, 0600)
}

// ReadRaw 读取并解析某订阅的 raw.yaml 为 yaml.Node。
// 文件不存在返回 ErrRawNotFound。
func ReadRaw(uid string) (*yaml.Node, error) {
	data, err := ReadRawFile(uid)
	if err != nil {
		return nil, err
	}
	return decodeRaw(data)
}

func decodeRaw(data []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("解析订阅原始配置失败: %w", err)
	}
	return &doc, nil
}

func ReadRawFile(uid string) ([]byte, error) {
	path, err := rawStoragePath(uid)
	if err != nil {
		return nil, err
	}
	return readRawAt(path)
}

func readRawAt(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, ErrRawNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("读取订阅原始配置失败: %w", err)
	}
	return data, nil
}

// WriteRaw 原子写入 raw.yaml（覆盖前自动保留历史快照）。
func WriteRaw(uid string, data []byte) error {
	return writeRaw(uid, data, "")
}

func writeRaw(uid string, data []byte, origin string) error {
	files, err := prepareRawUpdate(uid, data, origin)
	if err != nil {
		return err
	}
	for _, file := range files {
		if err := atomicWrite(file.Path, file.Data, 0600); err != nil {
			return err
		}
	}
	return nil
}

// RawFileUpdate is a file to publish when the subscription metadata commits.
type RawFileUpdate struct {
	Path string
	Data []byte
}

func PrepareRawUpdate(p Profile, data []byte) ([]RawFileUpdate, error) {
	return prepareRawUpdate(p.UID, data, rawOrigin(p.Source))
}

func prepareRawUpdate(uid string, data []byte, origin string) ([]RawFileUpdate, error) {
	p, err := RawPath(uid)
	if err != nil {
		return nil, err
	}
	previous, err := os.ReadFile(p)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var previousOrigin string
	if err == nil {
		previousOrigin, err = readRawOrigin(p, previous)
		if err != nil {
			return nil, err
		}
		if previousOrigin == "" {
			previousOrigin = origin
		}
		if origin == "" {
			origin = previousOrigin
		}
		if len(trimSpaceBytes(previous)) > 0 && !bytes.Equal(previous, data) {
			_, _ = saveSnapshot(SnapshotRaw, uid, previous, DefaultSnapshotRetention, previousOrigin)
		}
	}
	var files []RawFileUpdate
	if origin != "" {
		bindings := []rawSourceBinding{rawBinding(origin, data)}
		if previousOrigin != "" && !bytes.Equal(previous, data) {
			// A failure or interruption before publishing raw.yaml leaves the old
			// content associated with its old source and still usable offline.
			bindings = append(bindings, rawBinding(previousOrigin, previous))
		}
		bindingFile, err := prepareRawBindings(p, bindings...)
		if err != nil {
			return nil, err
		}
		files = append(files, bindingFile)
	}
	return append(files, RawFileUpdate{Path: p, Data: data}), nil
}

// WriteMergeField modifies a specific field in the global merge.yaml file while preserving structure.
func WriteMergeField(key string, value interface{}) error {
	data, err := ReadMerge()
	if err != nil {
		return err
	}

	var root yaml.Node
	if len(data) > 0 {
		if err := yaml.Unmarshal(data, &root); err != nil {
			return err
		}
	}

	if len(root.Content) == 0 {
		root = yaml.Node{
			Kind: yaml.DocumentNode,
			Content: []*yaml.Node{
				{Kind: yaml.MappingNode},
			},
		}
	}

	mapping := root.Content[0]
	if mapping.Kind != yaml.MappingNode {
		mapping = &yaml.Node{Kind: yaml.MappingNode}
		root.Content[0] = mapping
	}

	found := false
	for i := 0; i < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			// Update existing
			node := yaml.Node{}
			if err := node.Encode(value); err != nil {
				return err
			}
			mapping.Content[i+1] = &node
			found = true
			break
		}
	}

	if !found {
		// Append new key-value pair
		keyNode := &yaml.Node{Kind: yaml.ScalarNode, Value: key}
		valNode := &yaml.Node{}
		if err := valNode.Encode(value); err != nil {
			return err
		}
		mapping.Content = append(mapping.Content, keyNode, valNode)
	}

	out, err := marshalYAML2Spaces(&root)
	if err != nil {
		return err
	}

	return WriteMerge(out)
}

// ReadMerge 读取全局 merge.yaml 内容（原始字节）。
func ReadMerge() ([]byte, error) {
	p, err := MergePath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("读取覆写配置失败: %w", err)
	}
	if len(trimSpaceBytes(data)) == 0 {
		return nil, nil
	}
	return data, nil
}

// ReadMergeNode 读取并解析全局 merge.yaml 为 yaml.Node。
func ReadMergeNode() (*yaml.Node, error) {
	data, err := ReadMerge()
	if err != nil {
		return nil, err
	}
	if len(trimSpaceBytes(data)) == 0 {
		return nil, nil
	}
	return parseReadableMerge(data)
}

func parseReadableMerge(data []byte) (*yaml.Node, error) {
	doc, err := parseOverrideDocument(data)
	if err != nil {
		return nil, err
	}
	if err := validateMergeDocument(doc, true); err != nil {
		return nil, err
	}
	return doc, nil
}

// WriteMerge validates and atomically saves native Mihomo overrides, retaining
// the original bytes when replacing a legacy override file.
func WriteMerge(data []byte) error {
	if err := ValidateMergeWrite(data); err != nil {
		return err
	}
	p, err := MergePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		return fmt.Errorf("创建配置目录失败: %w", err)
	}
	previous, err := ReadMerge()
	if err != nil {
		return err
	}
	if err := backupLegacyMerge(p, previous); err != nil {
		return err
	}
	if err := PreserveLegacyRuleEdits(previous); err != nil {
		return err
	}
	snapshotMergeBeforeWrite(previous, data)
	return atomicWrite(p, data, 0600)
}

func ValidateMergeWrite(data []byte) error {
	doc, err := parseOverrideDocument(data)
	if err != nil {
		return fmt.Errorf("覆写 YAML 语法错误: %w", err)
	}
	return validateMergeDocument(doc, false)
}

// BackupMergeBeforeRestore keeps the same merge history as an interactive edit.
func BackupMergeBeforeRestore(previous, replacement []byte) error {
	path, err := MergePath()
	if err != nil {
		return err
	}
	if err := backupLegacyMerge(path, previous); err != nil {
		return err
	}
	snapshotMergeBeforeWrite(previous, replacement)
	return nil
}

func backupLegacyMerge(path string, previous []byte) error {
	if old, err := parseOverrideDocument(previous); err == nil {
		root := topLevelMapping(old)
		for i := 0; i < len(root.Content); i += 2 {
			if legacyMergeTarget(root.Content[i].Value) != "" {
				backup := fmt.Sprintf("%s.legacy-%x.bak", path, sha256.Sum256(previous))
				if err := atomicWrite(backup, previous, 0600); err != nil {
					return fmt.Errorf("backup legacy merge.yaml: %w", err)
				}
				break
			}
		}
	}
	return nil
}

func snapshotMergeBeforeWrite(previous, data []byte) {
	if len(trimSpaceBytes(previous)) > 0 && !bytes.Equal(previous, data) {
		_, _ = SaveMergeSnapshot(previous, DefaultSnapshotRetention)
	}
}

// CanRemoveProfileDir checks current ownership under the caller's config lock.
func CanRemoveProfileDir(subs []Profile, uid string) bool {
	raw, err := rawStoragePath(uid)
	if err != nil {
		return false
	}
	root, err := mihoshConfigDir()
	if err != nil {
		return false
	}
	dirs := []string{filepath.Dir(raw), filepath.Join(root, "history", "raw", uid)}
	rawInfo, err := os.Stat(raw)
	if err != nil && !os.IsNotExist(err) {
		return false
	}
	for _, sub := range subs {
		if sub.UID == uid {
			return false
		}
		if sub.Source.Kind != SourceLocal || sub.Source.Path == "" {
			continue
		}
		source, err := filepath.Abs(sub.Source.Path)
		if err != nil {
			return false
		}
		info, err := os.Stat(source)
		if err != nil && !os.IsNotExist(err) {
			return false
		}
		if info != nil && rawInfo != nil && os.SameFile(info, rawInfo) {
			return false
		}
		resolved, _ := filepath.EvalSymlinks(source)
		for _, dir := range dirs {
			realDir, _ := filepath.EvalSymlinks(dir)
			for _, base := range []string{dir, realDir} {
				if base == "" {
					continue
				}
				for _, path := range []string{source, resolved} {
					if rel, err := filepath.Rel(base, path); err == nil && filepath.IsLocal(rel) {
						return false
					}
				}
			}
		}
	}
	return true
}

// DeleteProfileDir 删除某订阅的整个目录（raw + 历史快照）。
// 目录不存在不报错。
func DeleteProfileDir(uid string) error {
	path, err := rawStoragePath(uid)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Dir(path)); err != nil {
		return fmt.Errorf("删除订阅目录失败: %w", err)
	}
	_ = DeleteRawSnapshots(uid)
	return nil
}

// atomicWrite 先写临时文件再 Rename 覆盖目标（避免半写损坏），并自动创建父目录。
func atomicWrite(path string, data []byte, perm os.FileMode) error {
	return fsutil.WriteFileAtomic(path, data, fsutil.WriteOptions{
		Perm:        perm,
		DirPerm:     0700,
		EnsureDir:   true,
		TempPattern: ".mihosh-profile-*",
	})
}

// mihoshConfigDir 返回 ~/.mihosh 配置目录。
// （从 config 包取，但为避免循环依赖此处独立实现，逻辑与 config.GetConfigDir 一致。）
var mihoshConfigDir = func() (string, error) {
	if root := os.Getenv("MIHOSH_CONFIG_DIR"); root != "" {
		if !filepath.IsAbs(root) {
			return "", errors.New("MIHOSH_CONFIG_DIR must be an absolute path")
		}
		return filepath.Clean(root), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".mihosh"), nil
}

// trimSpaceBytes 去除首尾空白字节（与 config.bytesTrimSpace 等价）。
func trimSpaceBytes(b []byte) []byte {
	for len(b) > 0 && isSpaceByte(b[0]) {
		b = b[1:]
	}
	for len(b) > 0 && isSpaceByte(b[len(b)-1]) {
		b = b[:len(b)-1]
	}
	return b
}

func isSpaceByte(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// marshalYAML2Spaces 以 2 空格缩进序列化。
func marshalYAML2Spaces(v interface{}) ([]byte, error) {
	return fsutil.MarshalYAMLIndent2(v)
}
