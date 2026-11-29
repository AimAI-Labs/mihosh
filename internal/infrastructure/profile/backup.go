package profile

// backup.go — 覆盖用户 config.yaml 前的备份与 rotate。
//
// 备份目录：~/.mihosh/config-backups/config.yaml.bak.<unix-ts>
// 定长保留最近 MaxBackups 个（避免无界增长），超限删最旧。

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// MaxBackups 保留的备份份数上限（与 spec 一致：10）。
const MaxBackups = 10

const configBackupPrefix = "config.yaml.bak."

// BackupConfig 在覆盖前把 targetPath 备份到 config-backups/。
//
//   - targetPath 不存在：不报错（视为首次生成），返回空备份名；
//   - 备份成功后按时间戳排序，删除超出 MaxBackups 的最旧备份。
//
// 返回备份文件名（不含目录）与错误。
func BackupConfig(targetPath string) (string, error) {
	if targetPath == "" {
		return "", fmt.Errorf("目标配置路径为空")
	}
	src, err := os.ReadFile(targetPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil // 目标不存在，无需备份
		}
		return "", fmt.Errorf("读取待备份配置失败: %w", err)
	}

	backupDir, err := configBackupsDir()
	if err != nil {
		return "", err
	}
	ts := time.Now().UnixNano()
	name := fmt.Sprintf("%s%020d", configBackupPrefix, ts)
	dst := filepath.Join(backupDir, name)
	for _, err := os.Stat(dst); err == nil; _, err = os.Stat(dst) {
		ts++
		name = fmt.Sprintf("%s%020d", configBackupPrefix, ts)
		dst = filepath.Join(backupDir, name)
	}
	if err := atomicWrite(dst, src, 0600); err != nil {
		return "", err
	}

	if err := rotateBackups(backupDir); err != nil {
		// rotate 失败不阻断主流程（备份已成功），仅返回错误供上层记录。
		return name, err
	}
	return name, nil
}

// configBackupsDir 返回 ~/.mihosh/config-backups 并确保目录存在。
func configBackupsDir() (string, error) {
	mihoshDir, err := mihoshConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(mihoshDir, "config-backups")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("创建备份目录失败: %w", err)
	}
	return dir, nil
}

// rotateBackups 保留最近 MaxBackups 个 config.yaml.bak.* 文件，删除多余的。
func rotateBackups(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("读取备份目录失败: %w", err)
	}

	type backup struct {
		name    string
		created time.Time
	}
	var backups []backup
	for _, e := range entries {
		stamp, ok := strings.CutPrefix(e.Name(), configBackupPrefix)
		if !ok || e.IsDir() {
			continue
		}
		value, err := strconv.ParseInt(stamp, 10, 64)
		if err != nil {
			continue
		}
		// Older releases used Unix seconds, while current filenames use padded nanoseconds.
		created := time.Unix(0, value)
		if len(stamp) <= 10 {
			created = time.Unix(value, 0)
		}
		backups = append(backups, backup{name: e.Name(), created: created})
	}
	if len(backups) <= MaxBackups {
		return nil
	}

	sort.Slice(backups, func(i, j int) bool { return backups[i].created.Before(backups[j].created) })
	for _, old := range backups[:len(backups)-MaxBackups] {
		if err := os.Remove(filepath.Join(dir, old.name)); err != nil {
			// 单个删除失败不中断，继续删其余。
			continue
		}
	}
	return nil
}
