package service

import (
	"path/filepath"
	"strings"

	"platform/pkg/errcode"
)

// MaxFileSize 是单文件大小上限：100MB。 | MaxFileSize is the maximum size of a single file: 100MB.
const MaxFileSize int64 = 100 << 20

// allowedTypes 是 MIME 白名单：图片、PDF、Office、文本、CSV 与 ZIP。 | allowedTypes is a MIME whitelist: images, PDF, Office, text, CSV, and ZIP.
// key 为小写扩展名，value 为落库使用的规范 Content-Type。 | key is the lowercase extension, value is the standard Content-Type used for storage.
var allowedTypes = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".bmp":  "image/bmp",
	".webp": "image/webp",
	".pdf":  "application/pdf",
	".doc":  "application/msword",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xls":  "application/vnd.ms-excel",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".ppt":  "application/vnd.ms-powerpoint",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".txt":  "text/plain",
	".csv":  "text/csv",
	".zip":  "application/zip",
}

// blockedExtensions 是显式拒绝的可执行与脚本类扩展名。 | blockedExtensions are explicitly denied executable and script extensions.
var blockedExtensions = map[string]struct{}{
	".exe": {}, ".bat": {}, ".cmd": {}, ".sh": {}, ".js": {}, ".vbs": {},
	".msi": {}, ".com": {}, ".scr": {}, ".dll": {}, ".jar": {}, ".ps1": {},
	".php": {}, ".jsp": {}, ".asp": {}, ".asa": {}, ".app": {}, ".dmg": {},
	".pkg": {}, ".bin": {}, ".so": {}, ".dylib": {},
}

// blockedMIMEPrefixes 是浏览器/客户端可能声明的可执行 MIME 前缀。 | blockedMIMEPrefixes is an executable MIME prefix that the browser/client may declare as executable.
var blockedMIMEPrefixes = []string{
	"application/x-msdownload",
	"application/x-msdos-program",
	"application/x-executable",
	"application/x-sharedlib",
	"application/x-shellscript",
	"application/x-sh",
	"application/octet-stream",
}

// SanitizeFileName 清洗文件名：去路径分隔符、控制字符与路径穿越片段， | SanitizeFileName Clean file name: remove path separators, control characters, and path traversal fragments,
// 仅保留最终的文件名部分并限制长度，防止对象 key 被构造出目录跳转。 | Only the final filename part is retained and length is limited to prevent object key from being constructed with directory traversal.
func SanitizeFileName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}

	// 过滤控制字符与残留的路径分隔符。 | Filters control characters and leftover path separators.
	cleaned := make([]rune, 0, len(name))
	for _, r := range name {
		if r < 0x20 || r == 0x7f || r == '/' || r == '\\' {
			continue
		}
		cleaned = append(cleaned, r)
	}
	name = strings.TrimSpace(string(cleaned))
	name = strings.ReplaceAll(name, "..", "")
	name = strings.Trim(name, ". ")
	if name == "" {
		return "", errcode.New(errcode.CodeInvalidArgument, "文件名不合法，清洗后为空")
	}

	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	if base == "" {
		return "", errcode.New(errcode.CodeInvalidArgument, "文件名不合法，缺少主文件名")
	}
	if runes := []rune(base); len(runes) > 80 {
		base = string(runes[:80])
	}
	if len(ext) > 16 {
		ext = ext[:16]
	}
	return base + ext, nil
}

// ValidateFileType 校验文件类型：命中可执行黑名单直接拒绝， | ValidateFileType verifies file type: hits executable blacklist and directly rejects,
// 未命中白名单同样拒绝，返回落库使用的规范 Content-Type。 | Requests not hitting the whitelist are also rejected, returning the standard Content-Type used for storing in the database.
func ValidateFileType(fileName, declared string) (string, error) {
	ext := strings.ToLower(filepath.Ext(fileName))
	if ext == "" {
		return "", errcode.New(errcode.CodeInvalidArgument, "文件缺少扩展名，无法识别类型")
	}
	if _, bad := blockedExtensions[ext]; bad {
		return "", errcode.New(errcode.CodeInvalidArgument, "禁止上传可执行/脚本类文件: "+ext)
	}
	contentType, ok := allowedTypes[ext]
	if !ok {
		return "", errcode.New(errcode.CodeInvalidArgument, "不支持的文件类型: "+ext+"（仅允许图片、PDF、Office、TXT、CSV、ZIP）")
	}
	if isBlockedMIME(declared) {
		return "", errcode.New(errcode.CodeInvalidArgument, "声明的 Content-Type 不允许: "+declared)
	}
	return contentType, nil
}

// isBlockedMIME 判断声明的 MIME 是否属于可执行类。 | isBlockedMIME determines whether the declared MIME belongs to an executable type.
func isBlockedMIME(declared string) bool {
	d := strings.ToLower(strings.TrimSpace(declared))
	if d == "" {
		return false
	}
	for _, prefix := range blockedMIMEPrefixes {
		if strings.HasPrefix(d, prefix) {
			return true
		}
	}
	return false
}
