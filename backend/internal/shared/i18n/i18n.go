package i18n

import (
	"strings"

	apperr "bossdesk/internal/shared/errors"
)

// Lang represents supported human-facing UI/Admin API languages.
type Lang string

const (
	LangEn Lang = "en"
	LangZh Lang = "zh"
)

// ParseAcceptLanguage picks the preferred human-facing language from an HTTP Accept-Language header.
func ParseAcceptLanguage(header string) Lang {
	lower := strings.ToLower(header)
	if strings.Contains(lower, "zh") {
		return LangZh
	}
	return LangEn
}

var codeMessages = map[Lang]map[apperr.Code]string{
	LangZh: {
		apperr.CodeInvalidInput:       "请求参数不合法",
		apperr.CodeUnauthorized:       "未认证或登录凭证已失效",
		apperr.CodeForbidden:          "无权执行该操作",
		apperr.CodeNotFound:           "请求的资源不存在",
		apperr.CodeConflict:           "资源状态或唯一性冲突",
		apperr.CodeGone:               "资源已失效",
		apperr.CodeDependencyCycle:    "检测到任务前置依赖存在循环引用",
		apperr.CodeSubtasksUnfinished: "仍有下游子任务未到达终态，无法完成上游任务",
		apperr.CodeInvalidState:       "当前任务状态不允许该操作",
		apperr.CodePayloadTooLarge:    "上传文件超过大小限制",
		apperr.CodeInternal:           "服务器内部错误",
	},
	LangEn: {
		apperr.CodeInvalidInput:       "Invalid request input",
		apperr.CodeUnauthorized:       "Unauthorized or expired credentials",
		apperr.CodeForbidden:          "Permission denied",
		apperr.CodeNotFound:           "Resource not found",
		apperr.CodeConflict:           "Resource conflict",
		apperr.CodeGone:               "Resource is no longer valid",
		apperr.CodeDependencyCycle:    "Circular task dependency detected",
		apperr.CodeSubtasksUnfinished: "Cannot complete parent task while child subtasks remain unfinished",
		apperr.CodeInvalidState:       "Operation is not allowed in current task state",
		apperr.CodePayloadTooLarge:    "Uploaded file exceeds size limit",
		apperr.CodeInternal:           "Internal server error",
	},
}

// TranslateErrorCode returns a localized summary for human-facing Admin endpoints.
func TranslateErrorCode(lang Lang, code apperr.Code, fallback string) string {
	if table, ok := codeMessages[lang]; ok {
		if msg, ok := table[code]; ok {
			return msg
		}
	}
	if fallback != "" {
		return fallback
	}
	return string(code)
}
