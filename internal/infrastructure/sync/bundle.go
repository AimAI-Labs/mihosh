package sync

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/fsutil"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	"gopkg.in/yaml.v3"
)

const (
	// BundleSchemaVersion is the current sync archive schema version.
	BundleSchemaVersion = 1
	// MaxArchiveBytes bounds total uncompressed archive size on import.
	MaxArchiveBytes = 16 << 20
	// MaxArchiveFileBytes bounds any single file entry inside an archive.
	MaxArchiveFileBytes = 4 << 20
)

var (
	// ErrInvalidArchive indicates a malformed or unsafe archive file.
	ErrInvalidArchive = errors.New("invalid mihosh sync archive")
	// ErrUnsupportedSchema indicates an archive schema newer than this client supports.
	ErrUnsupportedSchema = errors.New("unsupported sync archive schema version")
)

const (
	entryManifest   = "manifest.json"
	entryConfig     = "config.yaml"
	entryMerge      = "merge.yaml"
	entryRuleEdits  = "rule-edits.yaml"
	entryChainEdits = "chain-edits.yaml"
)

// Manifest describes the metadata of a portable backup/sync bundle.
type Manifest struct {
	SchemaVersion int       `json:"schema_version"`
	AppVersion    string    `json:"app_version"`
	Device        string    `json:"device"`
	ExportedAt    time.Time `json:"exported_at"`
	Redacted      bool      `json:"redacted"`
	RedactedCount int       `json:"redacted_count"`
	Files         []string  `json:"files"`
}

// PortablePreferences captures cross-device Mihosh preferences while excluding
// host-specific paths, core binaries, and controller/database secrets.
type PortablePreferences struct {
	TestURL             string                    `yaml:"test_url,omitempty" json:"test_url,omitempty"`
	Timeout             int                       `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	Language            string                    `yaml:"language,omitempty" json:"language,omitempty"`
	AutoRefreshInterval int                       `yaml:"auto_refresh_interval" json:"auto_refresh_interval"`
	Theme               string                    `yaml:"theme,omitempty" json:"theme,omitempty"`
	BorderStyle         string                    `yaml:"border_style,omitempty" json:"border_style,omitempty"`
	ShellProxy          bool                      `yaml:"shell_proxy,omitempty" json:"shell_proxy,omitempty"` // Legacy bundles only.
	FileDiffOptions     *profile.FileDiffOptions  `yaml:"file_diff_options,omitempty" json:"file_diff_options,omitempty"`
	DeviceAliases       map[string]string         `yaml:"device_aliases,omitempty" json:"device_aliases,omitempty"`
	PinnedGroups        []string                  `yaml:"pinned_groups,omitempty" json:"pinned_groups,omitempty"`
	HiddenGroups        []string                  `yaml:"hidden_groups,omitempty" json:"hidden_groups,omitempty"`
	SiteTests           []model.SiteTestConfig    `yaml:"site_tests,omitempty" json:"site_tests,omitempty"`
	CustomUnlockProbes  []model.CustomUnlockProbe `yaml:"custom_unlock_probes,omitempty" json:"custom_unlock_probes,omitempty"`
	AutoDisconnect      string                    `yaml:"auto_disconnect_on_switch,omitempty" json:"auto_disconnect_on_switch,omitempty"`
	GroupTestURLs       map[string]string         `yaml:"group_test_urls,omitempty" json:"group_test_urls,omitempty"`
	ProxyBypass         []string                  `yaml:"proxy_bypass,omitempty" json:"proxy_bypass,omitempty"`
}

// BundleConfig stores portable preferences and subscription metadata inside the archive.
type BundleConfig struct {
	Preferences PortablePreferences `yaml:"preferences"`
	Subs        []profile.Profile   `yaml:"subs,omitempty"`
	ActiveSub   string              `yaml:"active_sub,omitempty"`
}

// Bundle represents an in-memory portable snapshot of Mihosh settings, subscriptions,
// override YAML, custom rule edits, and proxy chain edits.
type Bundle struct {
	Manifest   Manifest
	Config     BundleConfig
	MergeYAML  []byte
	RuleEdits  []byte
	ChainEdits []byte
}

// BuildBundle constructs a portable Bundle from local Mihosh configuration and overlay files.
// When redact is true, portable overlays and subscription URLs use the default
// credential redaction policy.
func BuildBundle(cfg *config.Config, mergeYAML, ruleEdits, chainEdits []byte, redact bool) (Bundle, error) {
	if cfg == nil {
		c := config.DefaultConfig
		cfg = &c
	}

	hostname, _ := os.Hostname()
	redactedCount := 0

	prefs := PortablePreferences{
		TestURL:             cfg.TestURL,
		Timeout:             cfg.Timeout,
		Language:            cfg.Language,
		AutoRefreshInterval: cfg.AutoRefreshInterval,
		Theme:               cfg.Theme,
		BorderStyle:         cfg.BorderStyle,
	}
	if redact && prefs.TestURL != "" && prefs.TestURL != config.DefaultConfig.TestURL {
		prefs.TestURL = ""
		redactedCount++
	}
	if cfg.FileDiffOptions != nil {
		opts := *cfg.FileDiffOptions
		prefs.FileDiffOptions = &opts
	}
	if len(cfg.DeviceAliases) > 0 {
		prefs.DeviceAliases = maps.Clone(cfg.DeviceAliases)
	}
	if len(cfg.PinnedGroups) > 0 {
		prefs.PinnedGroups = append([]string(nil), cfg.PinnedGroups...)
	}
	if len(cfg.HiddenGroups) > 0 {
		prefs.HiddenGroups = append([]string(nil), cfg.HiddenGroups...)
	}
	for _, site := range cfg.SiteTests {
		cloned := site
		if redact && site.URL != "" {
			cloned.URL = RedactSubscriptionURL(site.URL)
			if cloned.URL != site.URL {
				redactedCount++
			}
		}
		prefs.SiteTests = append(prefs.SiteTests, cloned)
	}
	for _, probe := range cfg.CustomUnlockProbes {
		cloned := probe
		if redact && probe.URL != "" {
			cloned.URL = RedactSubscriptionURL(probe.URL)
			if cloned.URL != probe.URL {
				redactedCount++
			}
		}
		prefs.CustomUnlockProbes = append(prefs.CustomUnlockProbes, cloned)
	}
	if cfg.AutoDisconnect != "" {
		prefs.AutoDisconnect = cfg.AutoDisconnect
	}
	for group, rawURL := range cfg.GroupTestURLs {
		if redact && rawURL != "" && rawURL != config.DefaultConfig.TestURL {
			redactedCount++
			continue
		}
		if prefs.GroupTestURLs == nil {
			prefs.GroupTestURLs = make(map[string]string)
		}
		prefs.GroupTestURLs[group] = rawURL
	}
	if len(cfg.ProxyBypass) > 0 {
		prefs.ProxyBypass = append([]string(nil), cfg.ProxyBypass...)
	}

	subs := make([]profile.Profile, 0, len(cfg.Subs))
	for _, sub := range cfg.Subs {
		cloned := sub
		cloned.Update = profile.UpdateState{}
		if sub.Usage != nil {
			u := *sub.Usage
			cloned.Usage = &u
		}
		if redact {
			if cloned.Source.URL != "" {
				cloned.Source.URL = RedactSubscriptionURL(cloned.Source.URL)
				redactedCount++
			}
			// Do not leak host-specific local absolute path outside the machine when redacting.
			if cloned.Source.Kind == profile.SourceLocal && filepath.IsAbs(cloned.Source.Path) {
				cloned.Source.Path = filepath.Base(cloned.Source.Path)
			}
		}
		subs = append(subs, cloned)
	}

	files := []string{entryManifest, entryConfig}
	var outMerge, outRules, outChains []byte
	for _, overlay := range []struct {
		name string
		data []byte
		out  *[]byte
	}{
		{entryMerge, mergeYAML, &outMerge},
		{entryRuleEdits, ruleEdits, &outRules},
		{entryChainEdits, chainEdits, &outChains},
	} {
		if len(bytes.TrimSpace(overlay.data)) == 0 {
			continue
		}
		if redact {
			cleaned, count, err := redactBundleOverlay(overlay.name, overlay.data)
			if err != nil {
				return Bundle{}, fmt.Errorf("redact %s: %w", overlay.name, err)
			}
			*overlay.out = cleaned
			redactedCount += count
		} else {
			*overlay.out = append([]byte(nil), overlay.data...)
		}
		if len(*overlay.out) > 0 {
			files = append(files, overlay.name)
		}
	}

	return Bundle{
		Manifest: Manifest{
			SchemaVersion: BundleSchemaVersion,
			AppVersion:    model.Version,
			Device:        hostname,
			ExportedAt:    time.Now().UTC().Truncate(time.Second),
			Redacted:      redact,
			RedactedCount: redactedCount,
			Files:         files,
		},
		Config: BundleConfig{
			Preferences: prefs,
			Subs:        subs,
			ActiveSub:   cfg.ActiveSub,
		},
		MergeYAML:  outMerge,
		RuleEdits:  outRules,
		ChainEdits: outChains,
	}, nil
}

func redactBundleOverlay(name string, data []byte) ([]byte, int, error) {
	var fields any
	var err error
	switch name {
	case entryRuleEdits:
		var rules profile.RuleEdits
		rules, err = profile.DecodeRuleEdits(data)
		if err == nil {
			// A legacy directive can reference an anchor outside the portable fields.
			// Resolve each directive independently and preserve their application order.
			for i := 1; i < len(rules.Legacy.Content); i += 2 {
				var value any
				if err := rules.Legacy.Content[i].Decode(&value); err != nil {
					return nil, 0, errors.New("invalid legacy rule directive")
				}
				if err := rules.Legacy.Content[i].Encode(value); err != nil {
					return nil, 0, err
				}
			}
		}
		fields = rules
	case entryChainEdits:
		fields, err = profile.DecodeChainEdits(data)
	default:
		return RedactYAML(data)
	}
	if err != nil {
		return nil, 0, errors.New("invalid overlay fields")
	}
	encoded, err := marshalBundleYAML(fields)
	if err != nil {
		return nil, 0, err
	}
	return redactYAML(encoded, true)
}

// ContentSHA256 computes a deterministic SHA-256 digest of the bundle's semantic contents
// (excluding volatile ExportedAt/Device metadata so identical state yields identical hash).
func ContentSHA256(b Bundle) (string, error) {
	cfgBytes, err := marshalBundleYAML(b.Config)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	writeSection := func(name string, data []byte) {
		_, _ = h.Write([]byte(name))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write(data)
		_, _ = h.Write([]byte{0})
	}
	writeSection(entryConfig, cfgBytes)
	writeSection(entryMerge, b.MergeYAML)
	writeSection(entryRuleEdits, b.RuleEdits)
	writeSection(entryChainEdits, b.ChainEdits)
	return hex.EncodeToString(h.Sum(nil)), nil
}

func marshalBundleYAML(v any) ([]byte, error) {
	return fsutil.MarshalYAMLIndent2(v)
}

type archiveEntry struct {
	Name string
	Data []byte
}

func validateBundleFile(name string, data []byte) error {
	var doc yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(data))
	if dec.Decode(&doc) != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode || dec.Decode(&yaml.Node{}) != io.EOF {
		return fmt.Errorf("%w: expected one YAML mapping in %s", ErrInvalidArchive, name)
	}
	var err error
	switch name {
	case entryMerge:
		err = profile.ValidateMergeWrite(data)
	case entryRuleEdits:
		_, err = profile.DecodeRuleEdits(data)
	case entryChainEdits:
		_, err = profile.DecodeChainEdits(data)
	}
	if err != nil {
		return fmt.Errorf("%w: validate %s", ErrInvalidArchive, name)
	}
	return nil
}

func bundleEntries(b Bundle) ([]archiveEntry, error) {
	cfgBytes, err := marshalBundleYAML(b.Config)
	if err != nil {
		return nil, fmt.Errorf("encode bundle config: %w", err)
	}
	manifest := b.Manifest
	if manifest.SchemaVersion == 0 {
		manifest.SchemaVersion = BundleSchemaVersion
	}
	files := []string{entryManifest, entryConfig}
	entries := []archiveEntry{{Name: entryConfig, Data: cfgBytes}}
	if len(bytes.TrimSpace(b.MergeYAML)) > 0 {
		files = append(files, entryMerge)
		entries = append(entries, archiveEntry{Name: entryMerge, Data: b.MergeYAML})
	}
	if len(bytes.TrimSpace(b.RuleEdits)) > 0 {
		files = append(files, entryRuleEdits)
		entries = append(entries, archiveEntry{Name: entryRuleEdits, Data: b.RuleEdits})
	}
	if len(bytes.TrimSpace(b.ChainEdits)) > 0 {
		files = append(files, entryChainEdits)
		entries = append(entries, archiveEntry{Name: entryChainEdits, Data: b.ChainEdits})
	}
	if manifest.SchemaVersion != BundleSchemaVersion {
		return nil, ErrUnsupportedSchema
	}
	manifest.Files = files
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode manifest: %w", err)
	}
	manifestBytes = append(manifestBytes, '\n')
	entries = append([]archiveEntry{{Name: entryManifest, Data: manifestBytes}}, entries...)
	total := 0
	for _, e := range entries {
		if len(e.Data) > MaxArchiveFileBytes {
			return nil, fmt.Errorf("%w: entry %q exceeds size limit", ErrInvalidArchive, e.Name)
		}
		total += len(e.Data)
		if total > MaxArchiveBytes {
			return nil, fmt.Errorf("%w: archive exceeds total size limit", ErrInvalidArchive)
		}
	}
	for _, entry := range entries[1:] {
		if err := validateBundleFile(entry.Name, entry.Data); err != nil {
			return nil, err
		}
	}
	return entries, nil
}

// EncodeTarGz serializes a Bundle into a .tar.gz archive byte slice.
func EncodeTarGz(b Bundle) ([]byte, error) {
	entries, err := bundleEntries(b)
	if err != nil {
		return nil, err
	}
	modTime := b.Manifest.ExportedAt
	if modTime.IsZero() {
		modTime = time.Now().UTC()
	}

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{
			Name:    e.Name,
			Mode:    0600,
			Size:    int64(len(e.Data)),
			ModTime: modTime,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return nil, err
		}
		if _, err := tw.Write(e.Data); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		_ = gz.Close()
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	if buf.Len() > MaxArchiveBytes {
		return nil, fmt.Errorf("%w: compressed archive exceeds size limit", ErrInvalidArchive)
	}
	return buf.Bytes(), nil
}

// EncodeZip serializes a Bundle into a .zip archive byte slice.
func EncodeZip(b Bundle) ([]byte, error) {
	entries, err := bundleEntries(b)
	if err != nil {
		return nil, err
	}
	modTime := b.Manifest.ExportedAt
	if modTime.IsZero() {
		modTime = time.Now().UTC()
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		hdr := &zip.FileHeader{
			Name:     e.Name,
			Method:   zip.Deflate,
			Modified: modTime,
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := w.Write(e.Data); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	if buf.Len() > MaxArchiveBytes {
		return nil, fmt.Errorf("%w: compressed archive exceeds size limit", ErrInvalidArchive)
	}
	return buf.Bytes(), nil
}

func validateArchiveEntryName(raw string) (string, error) {
	if raw == "" || strings.ContainsRune(raw, 0) || strings.Contains(raw, "\\") {
		return "", fmt.Errorf("%w: unsafe entry path %q", ErrInvalidArchive, raw)
	}
	if strings.HasPrefix(raw, "/") {
		return "", fmt.Errorf("%w: absolute entry path %q", ErrInvalidArchive, raw)
	}
	cleaned := path.Clean(raw)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/") {
		return "", fmt.Errorf("%w: invalid nested or traversal path %q", ErrInvalidArchive, raw)
	}
	switch cleaned {
	case entryManifest, entryConfig, entryMerge, entryRuleEdits, entryChainEdits:
		return cleaned, nil
	default:
		return "", fmt.Errorf("%w: unexpected archive entry %q", ErrInvalidArchive, raw)
	}
}

func assembleDecodedBundle(files map[string][]byte) (Bundle, error) {
	manifestData, ok := files[entryManifest]
	if !ok {
		return Bundle{}, fmt.Errorf("%w: missing %s", ErrInvalidArchive, entryManifest)
	}
	var manifest Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return Bundle{}, fmt.Errorf("%w: parse manifest: %v", ErrInvalidArchive, err)
	}
	if manifest.SchemaVersion <= 0 || manifest.SchemaVersion > BundleSchemaVersion {
		return Bundle{}, fmt.Errorf("%w: %d", ErrUnsupportedSchema, manifest.SchemaVersion)
	}

	// An absent file list cannot distinguish an incomplete legacy backup
	// from an intentional deletion. Require an explicit full snapshot.
	if len(manifest.Files) != len(files) {
		return Bundle{}, fmt.Errorf("%w: incomplete file list", ErrInvalidArchive)
	}
	seen := make(map[string]bool)
	for _, name := range manifest.Files {
		data, exists := files[name]
		if !exists || seen[name] {
			return Bundle{}, fmt.Errorf("%w: inconsistent file list", ErrInvalidArchive)
		}
		seen[name] = true
		if name == entryManifest {
			continue
		}
		if err := validateBundleFile(name, data); err != nil {
			return Bundle{}, err
		}
	}

	cfgData, ok := files[entryConfig]
	if !ok {
		return Bundle{}, fmt.Errorf("%w: missing %s", ErrInvalidArchive, entryConfig)
	}
	var cfg BundleConfig
	if err := yaml.Unmarshal(cfgData, &cfg); err != nil {
		return Bundle{}, fmt.Errorf("%w: parse config.yaml: %v", ErrInvalidArchive, err)
	}

	return Bundle{
		Manifest:   manifest,
		Config:     cfg,
		MergeYAML:  files[entryMerge],
		RuleEdits:  files[entryRuleEdits],
		ChainEdits: files[entryChainEdits],
	}, nil
}

// DecodeTarGz safely parses and validates a .tar.gz archive into a Bundle.
func DecodeTarGz(data []byte) (Bundle, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return Bundle{}, fmt.Errorf("%w: %v", ErrInvalidArchive, err)
	}
	defer func() { _ = gz.Close() }()

	tr := tar.NewReader(gz)
	files := make(map[string][]byte)
	var total int64
	const maxArchiveEntries = 32
	entries := 0

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Bundle{}, fmt.Errorf("%w: %v", ErrInvalidArchive, err)
		}
		entries++
		if entries > maxArchiveEntries {
			return Bundle{}, fmt.Errorf("%w: too many archive entries", ErrInvalidArchive)
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			return Bundle{}, fmt.Errorf("%w: unsupported tar entry type %d for %q", ErrInvalidArchive, hdr.Typeflag, hdr.Name)
		}
		name, err := validateArchiveEntryName(hdr.Name)
		if err != nil {
			return Bundle{}, err
		}
		if _, dup := files[name]; dup {
			return Bundle{}, fmt.Errorf("%w: duplicate archive entry %q", ErrInvalidArchive, name)
		}
		if hdr.Size < 0 || hdr.Size > MaxArchiveFileBytes {
			return Bundle{}, fmt.Errorf("%w: entry %q exceeds size limit", ErrInvalidArchive, name)
		}
		limited := io.LimitReader(tr, MaxArchiveFileBytes+1)
		content, err := io.ReadAll(limited)
		if err != nil {
			return Bundle{}, fmt.Errorf("%w: read %q: %v", ErrInvalidArchive, name, err)
		}
		if int64(len(content)) > MaxArchiveFileBytes {
			return Bundle{}, fmt.Errorf("%w: entry %q exceeds size limit", ErrInvalidArchive, name)
		}
		total += int64(len(content))
		if total > MaxArchiveBytes {
			return Bundle{}, fmt.Errorf("%w: archive exceeds total size limit", ErrInvalidArchive)
		}
		files[name] = content
	}
	return assembleDecodedBundle(files)
}

// DecodeZip safely parses and validates a .zip archive into a Bundle.
func DecodeZip(data []byte) (Bundle, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Bundle{}, fmt.Errorf("%w: %v", ErrInvalidArchive, err)
	}
	files := make(map[string][]byte)
	var total int64
	const maxArchiveEntries = 32
	if len(zr.File) > maxArchiveEntries {
		return Bundle{}, fmt.Errorf("%w: too many archive entries", ErrInvalidArchive)
	}

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return Bundle{}, fmt.Errorf("%w: symlink entry %q is not allowed", ErrInvalidArchive, f.Name)
		}
		name, err := validateArchiveEntryName(f.Name)
		if err != nil {
			return Bundle{}, err
		}
		if _, dup := files[name]; dup {
			return Bundle{}, fmt.Errorf("%w: duplicate archive entry %q", ErrInvalidArchive, name)
		}
		rc, err := f.Open()
		if err != nil {
			return Bundle{}, fmt.Errorf("%w: open %q: %v", ErrInvalidArchive, name, err)
		}
		content, err := io.ReadAll(io.LimitReader(rc, MaxArchiveFileBytes+1))
		_ = rc.Close()
		if err != nil {
			return Bundle{}, fmt.Errorf("%w: read %q: %v", ErrInvalidArchive, name, err)
		}
		if int64(len(content)) > MaxArchiveFileBytes {
			return Bundle{}, fmt.Errorf("%w: entry %q exceeds size limit", ErrInvalidArchive, name)
		}
		total += int64(len(content))
		if total > MaxArchiveBytes {
			return Bundle{}, fmt.Errorf("%w: archive exceeds total size limit", ErrInvalidArchive)
		}
		files[name] = content
	}
	return assembleDecodedBundle(files)
}

// WriteArchiveFile encodes bundle as .zip (when path ends with .zip) or .tar.gz and writes atomically.
func WriteArchiveFile(targetPath string, b Bundle) (int, error) {
	if strings.TrimSpace(targetPath) == "" {
		return 0, errors.New("archive output path is required")
	}
	var data []byte
	var err error
	if strings.EqualFold(filepath.Ext(targetPath), ".zip") {
		data, err = EncodeZip(b)
	} else {
		data, err = EncodeTarGz(b)
	}
	if err != nil {
		return 0, err
	}
	if err = fsutil.WriteFileAtomic(targetPath, data, fsutil.WriteOptions{
		Perm:        0600,
		DirPerm:     0700,
		EnsureDir:   true,
		TempPattern: ".mihosh-export-*",
	}); err != nil {
		return 0, err
	}
	return len(data), nil
}

// ReadArchiveFile reads a .tar.gz or .zip archive (sniffing magic bytes) into a validated Bundle.
func ReadArchiveFile(sourcePath string) (Bundle, error) {
	if strings.TrimSpace(sourcePath) == "" {
		return Bundle{}, errors.New("archive input path is required")
	}
	info, err := os.Stat(sourcePath)
	if err != nil {
		return Bundle{}, err
	}
	if info.Size() > MaxArchiveBytes {
		return Bundle{}, fmt.Errorf("%w: file exceeds %d bytes limit", ErrInvalidArchive, MaxArchiveBytes)
	}
	data, err := os.ReadFile(sourcePath)
	if err != nil {
		return Bundle{}, err
	}
	return DecodeArchive(data)
}

// DecodeArchive auto-detects .zip vs .tar.gz by magic header bytes.
func DecodeArchive(data []byte) (Bundle, error) {
	if len(data) > MaxArchiveBytes {
		return Bundle{}, fmt.Errorf("%w: compressed archive exceeds size limit", ErrInvalidArchive)
	}
	if len(data) < 4 {
		return Bundle{}, fmt.Errorf("%w: file too small", ErrInvalidArchive)
	}
	// ZIP magic: PK\x03\x04
	if data[0] == 0x50 && data[1] == 0x4b && data[2] == 0x03 && data[3] == 0x04 {
		return DecodeZip(data)
	}
	// GZIP magic: \x1f\x8b
	if data[0] == 0x1f && data[1] == 0x8b {
		return DecodeTarGz(data)
	}
	return Bundle{}, fmt.Errorf("%w: unsupported archive format (expected .tar.gz or .zip)", ErrInvalidArchive)
}
