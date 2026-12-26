package common

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// ContainsLower 与 strings.Contains(strings.ToLower(text), lower) 等价。
// 常见的短 ASCII 字段可直接在栈上转换，保留 Unicode 大小写规则。
func ContainsLower(text, lower string) bool {
	var buf [128]byte
	if len(text) <= len(buf) {
		for i := 0; i < len(text); i++ {
			c := text[i]
			if c >= utf8.RuneSelf {
				return strings.Contains(strings.ToLower(text), lower)
			}
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			buf[i] = c
		}
		return strings.Contains(string(buf[:len(text)]), lower)
	}
	return strings.Contains(strings.ToLower(text), lower)
}

// FuzzyMatch checks if all characters of pattern appear in text sequentially, case-insensitive.
func FuzzyMatch(pattern, text string) bool {
	return fuzzyMatchLower(strings.ToLower(pattern), text)
}

func fuzzyMatchLower(pattern, text string) bool {
	if pattern == "" {
		return true
	}
	first, size := utf8.DecodeRuneInString(pattern)
	for _, r := range text {
		if unicode.ToLower(r) == first {
			pattern = pattern[size:]
			if pattern == "" {
				return true
			}
			first, size = utf8.DecodeRuneInString(pattern)
		}
	}
	return false
}
