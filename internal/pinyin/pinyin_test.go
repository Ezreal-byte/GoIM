package pinyin

import (
	"strings"
	"testing"
	"time"
)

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
		"万先生":    "wxs",
		"长城":     "cc",
		"沈括":     "sk",
		"晟睿":     "cr",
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

func TestSyllable(t *testing.T) {
	for r, want := range map[rune]string{
		'张': "zhang", '三': "san", '吕': "lv", 'A': "", '😀': "",
	} {
		if got := Syllable(r); got != want {
			t.Errorf("Syllable(%q) = %q, want %q", r, got, want)
		}
	}
}

func TestMatchesFullPinyin(t *testing.T) {
	for _, test := range []struct {
		text, query string
		want        bool
	}{
		{"张三", "zhangsan", true},
		{"张三", "ZhangSan", true},
		{"张三", "zhangs", true},
		{"张三", "zhang", true},
		{"张三", "san", true},
		{"张三", "zhang三", true},
		{"张三", "张san", true},
		{"张三", "zs", true},
		{"张三", "zhangsi", false},
		{"张三", "sanzhang", false},
		{"研发部", "yanfabu", true},
		{"研发部", "yanfa", true},
		{"单雄信", "shanxiongxin", true},
		{"单雄信", "danxiongxin", true},
		{"覃先生", "tanxiansheng", true},
		{"覃先生", "qinxiansheng", true},
		{"沈括", "shenkuo", true},
		{"沈括", "chenkuo", true},
		{"解缙", "xiejin", true},
		{"曾国藩", "zengguofan", true},
		{"仇英", "qiuying", true},
		{"区先生", "ouxiansheng", true},
		{"朴树", "piaoshu", true},
		{"查良镛", "zhaliangyong", true},
		{"翟天临", "zhaitianlin", true},
		{"盖聂", "genie", true},
		{"乐毅", "yueyi", true},
		{"万", "wan", true},
		{"万", "mo", true},
		{"万先生", "wxs", true},
		{"万先生", "wanxiansheng", true},
		{"沈括", "sk", true},
		{"晟", "cheng", true},
		{"晟", "sheng", true},
		{"长城", "changcheng", true},
		{"长城", "zhangcheng", true},
		{"长城", "chang", true},
		{"长城", "cc", true},
		{"长江", "changjiang", true},
		{"长", "chang", true},
		{"长", "zhang", true},
		{"王长", "wangchang", true},
		{"都", "du", true},
		{"都", "dou", true},
		{"首都", "shoudu", true},
		{"成都", "chengdu", true},
		{"王都", "wangdu", true},
		{"重庆", "chongqing", true},
		{"银行", "yinhang", true},
		{"李四2", "lisi2", true},
		{"李Work", "liwork", true},
		{"李Work", "liwor", true},
		{"Alice张", "alicezhang", true},
		{"张三", "18.49", false},
		{"张三", "zhang san", false},
	} {
		if got := Matches(test.text, test.query); got != test.want {
			t.Errorf("Matches(%q, %q) = %v, want %v", test.text, test.query, got, test.want)
		}
	}
}

func TestSyllableTableCoversTheBlock(t *testing.T) {
	table := syllableTable()
	if len(table.index) != lastHan-firstHan+1 {
		t.Fatalf("table has %d entries", len(table.index))
	}
	missing := 0
	for i, entry := range table.index {
		if entry == 0 {
			missing++
			continue
		}
		if int(entry) > len(table.dictionary) {
			t.Fatalf("entry %U points outside the dictionary", rune(firstHan+i))
		}
		syllable := table.dictionary[entry-1]
		if syllable == "" || syllable[0] != initials[i] {
			t.Fatalf("entry %U is %q, initial %q", rune(firstHan+i), syllable, initials[i])
		}
	}
	if missing > 200 {
		t.Fatalf("%d characters have no syllable", missing)
	}
}

func TestMatchesWorstCaseIsBounded(t *testing.T) {
	name := strings.Repeat("员", 28)
	query := strings.Repeat("yu", 28) + "z"
	start := time.Now()
	if Matches(name, query) {
		t.Fatal("worst-case query unexpectedly matched")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("worst-case query took %v, want bounded time", elapsed)
	}
	if !Matches(strings.Repeat("员", 4), "yuanyuanyuanyuan") {
		t.Fatal("positive multi-reading case stopped matching")
	}
}

func BenchmarkMatches(b *testing.B) {
	names := []string{"张三", "单雄信", "研发部", "李Work", "欧阳娜娜", "王小明"}
	for b.Loop() {
		for _, name := range names {
			Matches(name, "zhangsan")
			Matches(name, "zs")
		}
	}
}
