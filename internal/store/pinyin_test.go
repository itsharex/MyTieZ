package store

import "testing"

func TestMatchText(t *testing.T) {
	tests := []struct {
		name  string
		text  string
		query string
		want  bool
	}{
		{name: "empty query", text: "隐私保护", query: "", want: true},
		{name: "whitespace only query", text: "隐私保护", query: "   \t\n ", want: true},
		{name: "case insensitive substring", text: "Window Backdrop Mica", query: "mIcA", want: true},
		{name: "multi token AND all match", text: "外观与主题 窗口材质 Mica", query: "外观 mica", want: true},
		{name: "multi token AND partial mismatch", text: "外观与主题 窗口材质 Mica", query: "外观 acrylic", want: false},
		{name: "pinyin initials", text: "隐私保护", query: "ysbh", want: true},
		{name: "pinyin full", text: "开机自启动", query: "kaiji", want: true},
		{name: "pinyin mixed with english token", text: "隐私与规则 隐私保护 regex", query: "ysbh REGEX", want: true},
		{name: "pinyin uppercase query", text: "剪贴板行为", query: "JTB", want: true},
		{name: "non ascii symbol query", text: "Ctrl+V 粘贴", query: "ctrl+v", want: true},
		{name: "no match", text: "快捷键 呼出面板", query: "ziti", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := MatchText(tc.text, tc.query); got != tc.want {
				t.Fatalf("MatchText(%q, %q) = %v, want %v", tc.text, tc.query, got, tc.want)
			}
		})
	}
}
