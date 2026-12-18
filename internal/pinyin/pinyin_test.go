package pinyin

import "testing"

func TestInitials(t *testing.T) {
	for text, want := range map[string]string{
		"张三":     "zs",
		"单雄信":    "sxx",
		"曾国藩":    "zgf",
		"解缙":     "xj",
		"区先生":    "oxs",
		"简单":     "jd",
		"研发部 李四": "yfbls",
		"Alice":  "alice",
		"李Work":  "lwork",
		"王-五_6":  "ww6",
		"":       "",
		"😀":      "",
		"中文 ABC": "zwabc",
	} {
		if got := Initials(text); got != want {
			t.Errorf("Initials(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestMatches(t *testing.T) {
	for _, test := range []struct {
		text, query string
		want        bool
	}{
		{"张三", "zs", true},
		{"张三", "ZS", true},
		{"张三", "s", true},
		{"张三", "sz", false},
		{"研发部", "yfb", true},
		{"单雄信", "sxx", true},
		{"单雄信", "dxx", false},
		{"Alice", "al", false},
		{"张三", "18.49", false},
		{"张三", "张", false},
		{"张三", " ", false},
		{"李四2", "ls2", true},
	} {
		if got := Matches(test.text, test.query); got != test.want {
			t.Errorf("Matches(%q, %q) = %v, want %v", test.text, test.query, got, test.want)
		}
	}
}

func TestTableCoversTheBlock(t *testing.T) {
	if len(initials) != lastHan-firstHan+1 {
		t.Fatalf("table has %d entries", len(initials))
	}
	missing := 0
	for i := 0; i < len(initials); i++ {
		if initials[i] == 0 {
			missing++
		} else if initials[i] < 'a' || initials[i] > 'z' {
			t.Fatalf("entry %U is %q", rune(firstHan+i), initials[i])
		}
	}
	if missing > 200 {
		t.Fatalf("%d characters have no initial", missing)
	}
}
