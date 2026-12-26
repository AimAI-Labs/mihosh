package i18n

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/jeandeaual/go-locale"
)

//go:embed locales/en-US.json
var enJSON []byte

//go:embed locales/zh-CN.json
var zhJSON []byte

var (
	isChinese   bool
	initialized bool
	english     = sync.OnceValue(func() map[string]string { return loadCatalog(enJSON) })
	chinese     = sync.OnceValue(func() map[string]string { return loadCatalog(zhJSON) })
	mutex       sync.RWMutex
	revision    atomic.Uint64
)

// 内嵌词典不可变，首次使用该语言时才解析。中文缺少键时仍回退到英文。
func loadCatalog(data []byte) map[string]string {
	table := make(map[string]string, bytes.Count(data, []byte{'\n'}))
	_ = json.Unmarshal(data, &table)
	return table
}

// Revision identifies the active translation catalog for UI caches.
func Revision() uint64 { return revision.Load() }

// Init initializes the i18n system by detecting the system locale.
func Init() {
	mutex.Lock()
	defer mutex.Unlock()
	defer revision.Add(1)

	initialized = true

	// Detect system language
	isChinese = false
	localesList, err := locale.GetLocales()
	if err == nil && len(localesList) > 0 {
		if strings.HasPrefix(strings.ToLower(localesList[0]), "zh") {
			isChinese = true
		}
	}
}

// SetLanguageOverride overrides the auto-detected language
func SetLanguageOverride(lang string) {
	mutex.Lock()
	defer mutex.Unlock()
	previous := isChinese
	switch lang {
	case "zh-CN":
		isChinese = true
	case "en-US":
		isChinese = false
	case "auto", "":
		// Re-detect system language
		isChinese = false
		localesList, err := locale.GetLocales()
		if err == nil && len(localesList) > 0 {
			if strings.HasPrefix(strings.ToLower(localesList[0]), "zh") {
				isChinese = true
			}
		}
	}
	if previous != isChinese {
		revision.Add(1)
	}
}

// T translates a key. If the system is not Chinese, it uses the fallback dictionary.
// If the key is not found in the appropriate dictionary, it returns the key itself as a fallback.
func T(key string) string {
	mutex.RLock()
	defer mutex.RUnlock()

	if !initialized {
		return key
	}
	if isChinese {
		if val, ok := chinese()[key]; ok {
			return val
		}
	}
	if val, ok := english()[key]; ok {
		return val
	}
	return key
}

// IsChinese returns whether the current system language is detected as Chinese.
func IsChinese() bool {
	mutex.RLock()
	defer mutex.RUnlock()
	return isChinese
}

// Tf translates a key and formats it with arguments.
func Tf(key string, args ...interface{}) string {
	format := T(key)
	return fmt.Sprintf(format, args...)
}
