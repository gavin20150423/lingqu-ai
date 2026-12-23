package core

import "strings"

// 图像模型判定必须按分隔符切词，不能用子串匹配。
// 旧实现是 strings.Contains(model, "image")，任何别名只要含这几个字母就会被
// 当成图像模型：给它套上 2 分钟的图像重试预算、禁用自适应超时、并把探测切到
// /v1/images/generations，普通对话模型于是被探测成"失败"。
//
// imageModelTokens 是独立词元，imageModelPrefixes 覆盖没有分隔符可切的写法。
var imageModelTokens = map[string]struct{}{
	"image":    {},
	"images":   {},
	"imagen":   {},
	"imagegen": {},
	"dalle":    {},
}

var imageModelPrefixes = []string{"gpt-image-", "dall-e", "imagen-"}

// IsImageGenerationModel 判断模型名（或网关里的模型别名）是否指向图像生成。
// 平台差异由调用方自己收口，这里只看名字。
func IsImageGenerationModel(model string) bool {
	lower := strings.ToLower(strings.TrimSpace(model))
	if lower == "" {
		return false
	}
	if _, ok := imageModelTokens[lower]; ok {
		return true
	}
	for _, prefix := range imageModelPrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	for _, token := range strings.FieldsFunc(lower, isImageModelSeparator) {
		if _, ok := imageModelTokens[token]; ok {
			return true
		}
	}
	return false
}

func isImageModelSeparator(r rune) bool {
	switch r {
	case '-', '_', '.', '/', ':', ' ', '@':
		return true
	default:
		return false
	}
}
