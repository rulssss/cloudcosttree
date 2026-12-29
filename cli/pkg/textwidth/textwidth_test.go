package textwidth

import (
	"reflect"
	"strings"
	"testing"
)

func TestWidth(t *testing.T) {
	for s, want := range map[string]int{
		"": 0, "abc": 3, "Árbol ×2 — │": 12, "月": 2, "コスト内訳": 10, "（無料）": 8, "$5.00/月": 8, "⚠ ❌": 3, "ﾊﾝｶｸ": 4,
	} {
		if got := Of(s); got != want {
			t.Errorf("Of(%q) = %d, want %d", s, got, want)
		}
	}
	if got := PadRight("時間", 6) + "|" + PadLeft("月", 4) + "|" + PadRight("long", 2); got != "時間  |  月|long" {
		t.Errorf("padding = %q", got)
	}
}

func TestTruncate(t *testing.T) {
	for _, c := range []struct {
		s    string
		w    int
		want string
	}{
		{"abcdef", 6, "abcdef"}, {"abcdefg", 6, "abc..."}, {"abc", 2, ".."}, {"abc", 0, ""},
		{"データベース", 12, "データベース"}, {"データベース", 11, "データベ..."}, {"データベース", 8, "デー..."},
	} {
		got := Truncate(c.s, c.w)
		if got != c.want || Of(got) > c.w {
			t.Errorf("Truncate(%q, %d) = %q, want %q", c.s, c.w, got, c.want)
		}
	}
}

func TestWrap(t *testing.T) {
	for _, c := range []struct {
		s    string
		w    int
		want []string
	}{
		{"", 10, nil},
		{"one two  three", 7, []string{"one two", "three"}},
		{"averyveryverylongword x", 5, []string{"averyveryverylongword", "x"}},
		// No spaces in Japanese: it breaks between characters, never leaving
		// a 。 at the start of a line or a （ at the end of one.
		{"料金を計算できません。", 10, []string{"料金を計算", "できませ", "ん。"}},
		{"実際の料金（月）", 12, []string{"実際の料金", "（月）"}},
		// A name inside stays whole.
		{"これは monthly_stored_gb で指定", 12, []string{"これは", "monthly_stored_gb", "で指定"}},
	} {
		got := Wrap(c.s, c.w)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("Wrap(%q, %d) = %q, want %q", c.s, c.w, got, c.want)
		}
		if a, b := strings.Join(strings.Fields(c.s), ""), strings.ReplaceAll(strings.Join(got, ""), " ", ""); a != b {
			t.Errorf("Wrap lost text: %q -> %q", a, b)
		}
	}
}
