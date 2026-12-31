package service

import (
	"strings"
	"testing"
)

// TestSanitizeFileName 校验文件名清洗：去除路径分隔符与 ..、保留中文名。 | TestSanitizeFileName validates filename sanitation: removes path separators and .., retains Chinese names.
func TestSanitizeFileName(t *testing.T) {
	cases := []struct {
		in   string
		want string
		fail bool
	}{
		{in: "测试报告-中文名.txt", want: "测试报告-中文名.txt"},
		{in: "../../etc/passwd.pdf", want: "passwd.pdf"},
		{in: `..\..\windows\system32\a.dll`, want: "a.dll"},
		{in: "a/../../b.png", want: "b.png"},
		{in: "/abs/path/report.pdf", want: "report.pdf"},
		{in: "..", fail: true},
		{in: "", fail: true},
	}
	for _, c := range cases {
		got, err := SanitizeFileName(c.in)
		if c.fail {
			if err == nil {
				t.Fatalf("SanitizeFileName(%q) 应该失败，实际返回 %q", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("SanitizeFileName(%q) 意外失败: %v", c.in, err)
		}
		if got != c.want {
			t.Fatalf("SanitizeFileName(%q) = %q, want %q", c.in, got, c.want)
		}
		if strings.ContainsAny(got, `/\`) || strings.Contains(got, "..") {
			t.Fatalf("清洗结果仍含危险字符: %q", got)
		}
	}
}

// TestValidateFileType 校验 MIME/扩展名白名单与可执行文件拦截。 | TestValidateFileType verifies MIME/extension whitelist and executable file interception.
func TestValidateFileType(t *testing.T) {
	cases := []struct {
		name     string
		fileName string
		declared string
		fail     bool
	}{
		{name: "图片", fileName: "a.png", declared: "image/png"},
		{name: "PDF", fileName: "a.pdf", declared: "application/pdf"},
		{name: "Word", fileName: "a.docx", declared: "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
		{name: "纯文本", fileName: "a.txt", declared: "text/plain"},
		{name: "压缩包", fileName: "a.zip", declared: "application/zip"},
		{name: "脚本拒绝", fileName: "a.sh", declared: "text/x-sh", fail: true},
		{name: "可执行文件拒绝", fileName: "a.exe", declared: "application/octet-stream", fail: true},
		{name: "非法扩展名拒绝", fileName: "a.unknownext", declared: "application/octet-stream", fail: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ValidateFileType(c.fileName, c.declared)
			if c.fail && err == nil {
				t.Fatalf("%s 应被拒绝", c.fileName)
			}
			if !c.fail && err != nil {
				t.Fatalf("%s 不应被拒绝: %v", c.fileName, err)
			}
		})
	}
}
