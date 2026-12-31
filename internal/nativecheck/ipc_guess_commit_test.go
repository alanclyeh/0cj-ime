//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/zigen"
)

// 測試驅動程式讀這個環境變數。開好輸入框之後再改，不影響已經開的。
func guessCommit(t *testing.T, on bool) {
	t.Helper()
	t.Setenv("ZC_TEST_GUESS_AUTO_COMMIT", map[bool]string{true: "1", false: "0"}[on])
}

// 猜測已經列出，打 root 送出反白的字，組字區只剩 text。
func (s *sessionBox) wantNext(root, text string) string {
	s.engine.Helper()
	c := s.last.Candidates
	if c == nil || c.Highlight < 0 || !strings.HasPrefix(c.Items[c.Highlight].Note, "猜測") {
		s.engine.Fatalf("組字 %q 沒有列出猜測：%+v", s.last.Text(), c)
	}
	want := c.Items[c.Highlight].Text
	if snap := s.key(root); snap.Commit != want || snap.Text() != text || !snap.Handled || snap.Bell {
		s.engine.Fatalf("猜測後打 %q：送出 %q、組字 %q，應為 %q、%q", root, snap.Commit, snap.Text(), want, text)
	}
	return want
}

// 同一串按鍵，開啟與關閉的每一步都相同。
func wantSameOff(t *testing.T, open func() *sessionBox, keys ...string) {
	t.Helper()
	guessCommit(t, true)
	on := open()
	guessCommit(t, false)
	off := open()
	for i, k := range keys {
		a, b := on.key(k), off.key(k)
		a.Revision, b.Revision = 0, 0
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("%q 第 %d 鍵：開啟 %+v %+v，關閉 %+v %+v", keys, i, a, a.Candidates, b, b.Candidates)
		}
	}
}

func split(keys string) []string { return strings.Split(keys, "") }

func TestGuessCommitCangjie(t *testing.T) {
	guessCommit(t, true)
	for _, preset := range quickPresets {
		t.Run(preset, func(t *testing.T) {
			s := cangjieSession(t, preset, 0)
			// 打滿五碼直接列出，不必按空白。
			if snap := s.typeKeys("yrhih"); !slices.Equal(texts(snap), []string{"謝"}) || snap.Commit != "" || snap.Bell || snap.Candidates.Highlight != 0 {
				t.Fatalf("打滿後 %+v %+v", snap, snap.Candidates)
			}
			s.wantNext("v", "女")
			s.typeKeys("nd")
			s.wantCommit(" ", "好")
			// 不滿五碼，沒按空白就接在後面，按過才送。
			if snap := s.typeKeys("vx"); snap.Candidates != nil {
				t.Fatalf("沒按空白就列出 %q", texts(snap))
			}
			if snap := s.key("d"); snap.Text() != "女難木" || snap.Commit != "" || snap.Candidates != nil {
				t.Fatalf("沒按空白 %+v", snap)
			}
			s.press(" ")
			s.wantNext("o", "人")
			s.typeKeys("nf")
			s.wantCommit(" ", "你")
			// 漏打的碼在按過空白之後補打，是下一個字的第一碼。
			s.typeKeys("yrhh")
			s.press(" ")
			if got := s.wantNext("i", "戈"); got != "謝" {
				t.Errorf("送出 %q", got)
			}
			s.press(proto.KeyEscape)
			// 連著兩個字都打錯。
			s.typeKeys("yrhih")
			s.wantNext("y", "卜")
			s.typeKeys("rhih")
			s.wantNext("a", "日")
			s.wantCommit(" ", "日")
			// 送出反白的字，不一定是第一個。
			s.typeKeys("vxd")
			first := texts(s.key(" "))[0]
			s.press("Down")
			if got := s.wantNext("a", "日"); s.last.Commit != got || preset == "0c" && got == first {
				t.Errorf("移動反白後送出 %q，第一個是 %q", got, first)
			}
			s.press(proto.KeyEscape)
			// 選字鍵、空白、Enter、Backspace、Esc 照舊。
			for _, k := range []string{"1", "KP1", " ", proto.KeyEnter} {
				s.typeKeys("yrhih")
				s.wantCommit(k, "謝")
			}
			s.typeKeys("yrhih")
			if snap := s.key(proto.KeyBackspace); snap.Text() != "卜口竹戈" || snap.Commit != "" || snap.Candidates != nil {
				t.Errorf("Backspace %+v", snap)
			}
			if snap := s.key("i"); snap.Text() != "卜口竹戈戈" || snap.Commit != "" {
				t.Errorf("退格後改碼 %+v", snap)
			}
			s.press(proto.KeyEscape)
			if s.composing() {
				t.Error("Esc 沒有清掉")
			}
		})
	}
}

// 關閉時打滿不列、按過空白也接在後面。
func TestGuessCommitOff(t *testing.T) {
	guessCommit(t, false)
	s := cangjieSession(t, "0c", 0)
	if snap := s.typeKeys("yrhih"); snap.Candidates != nil {
		t.Fatalf("列出 %q", texts(snap))
	}
	s.press(" ")
	if snap := s.key("v"); snap.Commit != "" || !snap.Bell || snap.Text() != "卜口竹戈竹" {
		t.Errorf("第六碼 %+v", snap)
	}
	s.press(proto.KeyEscape)
	s.typeKeys("vx")
	s.press(" ")
	if snap := s.key("d"); snap.Commit != "" || snap.Text() != "女難木" {
		t.Errorf("接著打 %+v", snap)
	}
	b := tableSession(t, "table", "0c", 0, defaultTable())
	if snap := b.typeKeys("abcx"); snap.Candidates != nil {
		t.Fatalf("碼表列出 %q", texts(snap))
	}
	b.press(" ")
	if snap := b.key("c"); snap.Commit != "" || snap.Text() != "C" {
		t.Errorf("碼表接著打 %+v", snap)
	}
}

func TestGuessCommitTables(t *testing.T) {
	guessCommit(t, true)
	for _, kind := range []string{"lingmi", "table"} {
		s := tableSession(t, kind, "0c", 0, defaultTable())
		s.typeKeys("abcx") // 最長四碼
		if got := s.wantNext("c", "C"); got != "他" {
			t.Errorf("%s 送出 %q", kind, got)
		}
		s.typeKeys("d")
		s.wantCommit(" ", "妤")
		if snap := s.typeKeys("abd"); snap.Candidates != nil {
			t.Errorf("%s 沒按空白就列出 %q", kind, texts(snap))
		}
		s.press(" ")
		s.wantNext("[", "[")
		s.typeKeys("a")
		s.wantCommit(" ", "你")
	}
	// 行列最長五碼，大易四碼。
	array := builtinSession(t, "array", "0c", 0)
	for _, code := range []string{"cafz ", "aaabz"} {
		array.typeKeys(code)
		array.wantNext("a", "1-")
		array.press(proto.KeyEscape)
	}
	dayi := dayiSession(t)
	for _, code := range []string{"ccx ", "ccax"} {
		dayi.typeKeys(code)
		dayi.wantNext("c", "鹿")
		dayi.press(proto.KeyEscape)
	}
	// 大易的數字是字根，不是選字鍵；= 是符號碼的第一鍵。
	dayi.typeKeys("ccax")
	dayi.wantNext("1", "言")
	dayi.press(proto.KeyEscape)
	dayi.typeKeys("ccax")
	if got := dayi.wantNext("=", "="); got != "明" {
		t.Errorf("大易送出 %q", got)
	}
	dayi.typeKeys(",")
	dayi.wantCommit(" ", "，")
	// 沒有 a 開頭的碼，不能當第一碼。
	for _, code := range []string{"ccx ", "ccax"} {
		dayi.typeKeys(code)
		before := dayi.key("Down")
		if snap := dayi.key("a"); !snap.Bell || snap.Commit != "" || snap.Text() != before.Text() || !reflect.DeepEqual(snap.Candidates, before.Candidates) {
			t.Errorf("大易 %q 之後按 a：%+v", code, snap)
		}
		dayi.press(proto.KeyEscape)
	}
}

// 出貨的大易碼表不在這份原始碼裡，另編一份小的。
func dayiSession(t *testing.T) *sessionBox {
	t.Helper()
	table, err := zigen.Dayi([]byte("cc\t麻 麀\nccab\t明\nccac\t妤\nx\t水\n1a\t謝\n"), []byte("=\t＝\n=,\t，\n"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := table.Encode()
	if err != nil {
		t.Fatal(err)
	}
	data := quickPack(t, quickWords())
	if err := os.WriteFile(filepath.Join(data, "zigen", "dayi.bin"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	p, _ := inputstyle.Get("0c")
	e := connectEngine(t, startStyledIPC(t, data, 0, filepath.Join(t.TempDir(), "user.json"), p, styleBits(p.Behavior, 0)))
	return &sessionBox{engine: e, id: e.openKind("dayi").Session}
}

// 按鍵同時是選字鍵與字根時選字。
func TestGuessCommitSelectionKeysFirst(t *testing.T) {
	spec := defaultTable()
	spec.selection = "zsdf"
	open := func() *sessionBox { return tableSession(t, "table", "0c", 0, spec) }
	guessCommit(t, true)
	s := open()
	s.typeKeys("abcx")
	s.wantCommit("z", "他")
	// 沒有第二個字，不送出也不當字根。
	s.typeKeys("abcx")
	if snap := s.key("s"); snap.Commit != "" || snap.Text() != "ＡB火CX" {
		t.Errorf("選不到時 %+v", snap)
	}
	s.wantNext("b", "B火")
	s.press(proto.KeyEscape)
	// xyz 有字，但猜測已經列出，z 標示成選字鍵，就是選字。
	s.typeKeys("xy")
	s.press(" ")
	if s.last.Candidates == nil || s.last.Candidates.Items[0].Key != "z" {
		t.Fatalf("候選 %+v", s.last.Candidates)
	}
	s.wantCommit("z", texts(s.last)[0])
	// 行列的數字是選字鍵，不能當第一碼。
	a := builtinSession(t, "array", "0c", 0)
	a.typeKeys("cafz")
	a.press(" ")
	a.wantCommit("1", texts(a.last)[0])
}

// 碼有對應的字、*、猜不到、簡碼、符號碼都和關閉時相同，速成也是。
func TestGuessCommitLeavesTheRest(t *testing.T) {
	cangjie := func() *sessionBox { return cangjieSession(t, "0c", 0) }
	for _, keys := range []string{
		"yrhhiv ", "vndv", "vnd vnd ", "a2a ", // 有對應的字
		"v*dn", "v* n", "yr*hiv", "yr*hi v", // 忘記的字根
		"qqqqqv", "qqqqq v", "qq q", // 猜不到
		"vxd,", "vxd1", "zxab ",
	} {
		wantSameOff(t, cangjie, split(keys)...)
	}
	ahead := func() *sessionBox { return aheadSession(t, "0c", "cangjie", 0) }
	for _, keys := range []string{"zdabc d", "yyyaa d", "yyyab d"} { // 符號碼
		wantSameOff(t, ahead, split(keys)...)
	}
	table := func() *sessionBox { return tableSession(t, "table", "0c", 0, defaultTable()) }
	for _, keys := range []string{"abcda ", "abcdaa", "qqqqq", "qqqq cd ", "ab c", "a*c c", "cd2"} {
		wantSameOff(t, table, split(keys)...)
	}
	lingmi := func() *sessionBox { return tableSession(t, "lingmi", "0c", 0, defaultTable()) }
	for _, keys := range []string{"abvv", "abcdv", "abcdx", "abr "} {
		wantSameOff(t, lingmi, split(keys)...)
	}
	array := func() *sessionBox { return builtinSession(t, "array", "0c", 0) }
	for _, keys := range []string{"a1", "ca2", "a a", "caf a", "w1a", "aaab1a", "aaab1 a", "w1 2", "w19", "m,hua7caf", "m,hua 7caf"} {
		wantSameOff(t, array, split(keys)...)
	}
	dayi := func() *sessionBox { return dayiSession(t) }
	for _, keys := range []string{"=,", "=, a", "= ", "cc c", "cc'", "cca=c", "cca= c"} {
		wantSameOff(t, dayi, split(keys)...)
	}
	quick := func() *sessionBox { return quickSession(t) }
	wantSameOff(t, quick, "o", "f", "v", "d", "q", "q", " ", "v", proto.KeyBackspace, "Down", " ", proto.KeyEnter)
}

// 先猜字的候選不算猜測錯碼：再打字根是接著打同一個字。
func TestGuessCommitWithGuessAhead(t *testing.T) {
	guessCommit(t, true)
	s := aheadSession(t, "0c", "cangjie", ipcGuessAhead)
	s.wantAhead("da", -1, "麵|Tab")
	if snap := s.key("b"); snap.Commit != "" || snap.Text() != "木日月" {
		t.Fatalf("接著打 %+v", snap)
	}
	s.press(proto.KeyBackspace)
	// 用方向鍵選了先猜的字，還是接著打。
	s.press("Down")
	if snap := s.key("b"); snap.Commit != "" || snap.Text() != "木日月" {
		t.Fatalf("移動反白後接著打 %+v", snap)
	}
	s.press(proto.KeyBackspace, " ")
	s.wantNext("h", "竹")
	s.press(proto.KeyEscape)
	// 有對應的字時，後面的猜測也不算。
	s.wantAhead("em", 0, "江|", "河|", "旦|猜測")
	if snap := s.key("n"); snap.Commit != "" || snap.Text() != "水一弓" {
		t.Fatalf("江 後面接著打 %+v", snap)
	}
	s.press(proto.KeyEscape)
	// 猜不到錯碼，畫面上還是先猜的字。
	s.typeKeys("xn")
	if snap := s.key(" "); !snap.Bell || !slices.Equal(texts(snap), []string{"齉"}) {
		t.Fatalf("猜不到 %+v", snap)
	}
	if snap := s.key("h"); snap.Commit != "" || snap.Text() != "難弓竹" {
		t.Fatalf("猜不到之後接著打 %+v", snap)
	}
	s.press(proto.KeyEscape)
	s.typeKeys("e")
	s.wantCommit("Tab", "法")
	// 打滿的錯碼照樣送出，新的字根馬上有先猜的字。
	s.wantAhead("yrhhx", 0, "謝|猜測")
	if s.wantNext("d", "木"); !slices.Equal(texts(s.last), []string{"木", "林", "麥", "麵"}) {
		t.Errorf("下一個字的候選 %q", texts(s.last))
	}
}

// 送出的字是下一個字的前文：「肉」後面「麵」排前面。
func TestGuessCommitContext(t *testing.T) {
	guessCommit(t, true)
	s := aheadSession(t, "0c", "cangjie", 0)
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	s.typeKeys("dab")
	if got := texts(s.key(" ")); got[0] != "麥" {
		t.Fatalf("沒有前文時 %q", got)
	}
	s.press(proto.KeyEscape)
	s.typeKeys("obx")
	s.press(" ")
	if got := s.wantNext("d", "木"); got != "肉" {
		t.Fatalf("送出 %q", got)
	}
	s.typeKeys("ab")
	if got := texts(s.key(" ")); got[0] != "麵" {
		t.Errorf("「肉」後面 %q", got)
	}
	// 外殼只在開始組字時帶前文，自動送出的字要接上去。
	for _, simplified := range []bool{false, true} {
		for _, left := range []string{"", "牛"} {
			s = aheadSession(t, "0c", "cangjie", ipcGuessAhead)
			s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
			s.send(proto.Request{Type: proto.OutputSimplified, On: simplified})
			s.send(proto.Request{Type: proto.Key, Key: "o", Left: &left})
			s.typeKeys("bx")
			s.press(" ")
			s.wantNext("d", "木")
			if got := texts(s.last); !slices.Equal(got[:2], []string{"木", "麵"}) {
				t.Errorf("外殼帶 %q、簡體 %v：%q", left, simplified, got)
			}
		}
	}
}

func TestGuessCommitCompletion(t *testing.T) {
	guessCommit(t, true)
	for _, flags := range []int{0, ipcGuessAhead} {
		s := aheadSessionWith(t, "0c", "cangjie", flags, map[string]float64{"日子": .05})
		s.typeKeys("yrhhx")
		if s.last.Suggestion != "" {
			t.Errorf("猜測不該有補全提示 %q", s.last.Suggestion)
		}
		if snap := s.key("Tab"); snap.Commit != "" || snap.Text() != "卜口竹竹難" || snap.Candidates == nil {
			t.Errorf("猜測時按 Tab %+v", snap)
		}
		s.wantNext("a", "日")
		if s.last.Suggestion != "日子" {
			t.Fatalf("下一個字的補全提示 %q", s.last.Suggestion)
		}
		s.wantCommit("Tab", "日子")
	}
}

// 自動送出後只剩一個字根，連按兩次不能刪到剛送出的字。
func TestGuessCommitDoubleBackspace(t *testing.T) {
	guessCommit(t, true)
	auto := func(s *sessionBox) {
		s.typeKeys("yrhih")
		s.wantNext("v", "女")
	}
	for _, c := range []struct {
		ms, gap int
		kept    bool
	}{{200, 0, true}, {100, 0, true}, {100, 200, true}, {100, 380, false}, {200, 230, true}, {200, 380, false}, {0, 0, false}} {
		eraseWithin(t, c.ms)
		s := cangjieSession(t, "0c", 0)
		auto(s)
		s.wantErase("", true)
		time.Sleep(time.Duration(c.gap) * time.Millisecond)
		s.wantErase("", c.kept)
		s.wantErase("", false) // 只吃一下
	}
	eraseWithin(t, 200)
	s := cangjieSession(t, "0c", 0)
	// 多打的字根刪掉後又只剩一個，還是保護。
	auto(s)
	s.typeKeys("n")
	s.wantErase("女", true)
	time.Sleep(350 * time.Millisecond)
	s.wantErase("", true)
	s.wantErase("", true)
	s.wantErase("", false)
	// Esc 照舊，之後的 Backspace 交給程式。
	auto(s)
	s.press(proto.KeyEscape)
	s.wantErase("", false)
	// 新的字根打完或原樣送出之後，下一個字不受影響。
	for _, end := range []string{"nd ", "\n"} {
		auto(s)
		if end == "\n" {
			s.wantCommit(proto.KeyEnter, "v")
		} else {
			s.typeKeys("nd")
			s.wantCommit(" ", "好")
		}
		s.typeKeys("a")
		s.wantErase("", true)
		s.wantErase("", false)
	}
	b := tableSession(t, "table", "0c", 0, defaultTable())
	b.typeKeys("abcx")
	b.wantNext("c", "C")
	b.wantErase("", true)
	b.wantErase("", true)
	b.wantErase("", false)
	// 猜不到之後重打的碼，前面不是剛送出的字。
	b.typeKeys("abcx")
	b.wantNext("q", "Q")
	b.typeKeys("q c")
	b.wantErase("", true)
	b.wantErase("", false)
	// 下一個字是自己選的，再下一個字根也不受影響。
	d := dayiSession(t)
	d.typeKeys("ccax")
	d.wantNext("c", "鹿")
	d.typeKeys("c ")
	if snap := d.key("x"); snap.Commit != "麻" || snap.Text() != "水" {
		t.Fatalf("同碼字後接著打 %+v", snap)
	}
	d.wantErase("", true)
	d.wantErase("", false)
}

// 私密輸入框裡，自動送出的那一鍵也不能提示自訂詞。
func TestGuessCommitPrivate(t *testing.T) {
	guessCommit(t, true)
	s := aheadSession(t, "0c", "cangjie", 0, rootWords)
	zigenPhrase(t, s.engine, proto.VocabRequest{Op: proto.VocabPhraseAdd, Texts: []string{"日子"}})
	s.typeKeys("yrhhxa")
	if s.last.Commit != "謝" || s.last.Suggestion != "日子" {
		t.Fatalf("一般輸入框 %+v", s.last)
	}
	s.press(proto.KeyEscape)
	for _, k := range split("yrhhxa") {
		s.send(proto.Request{Type: proto.Key, Key: k, Private: true})
	}
	if s.last.Commit != "謝" || s.last.Text() != "日" || s.last.Suggestion != "" {
		t.Errorf("私密輸入框送出 %q、提示 %q", s.last.Commit, s.last.Suggestion)
	}
	// 大易的 = 一般會提示開 Emoji 選單，私密輸入框不能。
	for _, private := range []bool{false, true} {
		d := dayiSession(t)
		for _, k := range split("ccax=") {
			d.send(proto.Request{Type: proto.Key, Key: k, Private: private})
		}
		if c := d.last.Candidates; d.last.Commit != "明" || c == nil || (c.Title == "") != private {
			t.Errorf("大易私密 %v：送出 %q、候選 %+v", private, d.last.Commit, c)
		}
	}
}

func TestGuessCommitSurvivesRandomKeys(t *testing.T) {
	guessCommit(t, true)
	eraseWithin(t, 200)
	keys := []string{" ", " ", " ", "1", "2", "KP1", ",", "*", "=", "Tab", "Down", "Up", "Left", "PageDown", "Home", "End", proto.KeyBackspace, proto.KeyBackspace, proto.KeyEscape, proto.KeyEnter}
	overlap := defaultTable()
	overlap.selection = "asdfv"
	for i, c := range []struct {
		open        func() *sessionBox
		roots, last string
		key, want   string
	}{
		{func() *sessionBox { return aheadSession(t, "0c", "cangjie", ipcGuessAhead) }, "dabemyrhxnz", "d", " ", "木"},
		{func() *sessionBox { return cangjieSession(t, "microsoft", 0) }, "vndpabqzxyrhi", "vnd", " ", "好"},
		{func() *sessionBox { return tableSession(t, "table", "0c", 0, overlap) }, "abcdvsqxyz,[", "xyz", " ", "世界"},
		{func() *sessionBox { return tableSession(t, "lingmi", "0c", 0, defaultTable()) }, "abcdvrsfqxyz,[", "xyz", " ", "世界"},
		{func() *sessionBox { return builtinSession(t, "array", "0c", 0) }, "abcfzw.,/xmeg", "caf ", "2", "汙"},
		{func() *sessionBox { return dayiSession(t) }, "abcx1=", "cc ", "'", "麀"},
	} {
		s := c.open()
		r := rand.New(rand.NewPCG(5, uint64(i)))
		for range 4000 {
			switch x := r.IntN(100); {
			case x < 70:
				s.key(string(c.roots[r.IntN(len(c.roots))]))
			case x < 96:
				s.key(keys[r.IntN(len(keys))])
			case x < 98:
				s.send(proto.Request{Type: proto.Select, Index: r.IntN(4)})
			case x < 99:
				s.send(proto.Request{Type: proto.Commit})
			default:
				s.send(proto.Request{Type: proto.Toggle})
			}
		}
		s.send(proto.Request{Type: proto.Cancel})
		s.send(proto.Request{Type: proto.Mode})
		s.typeKeys(c.last)
		s.wantCommit(c.key, c.want)
	}
}

// 設定檔的值到引擎，health 回報實際使用的值。
func TestGuessCommitSetting(t *testing.T) {
	for _, c := range []struct{ field, want string }{
		{`,"guess_auto_commit":true`, "true"}, {`,"guess_auto_commit":false`, "false"}, {"", "false"},
		{`,"guess_auto_commit":"true"`, "false"}, {`,"guess_auto_commit":1`, "false"}, {`,"guess_auto_commit":null`, "false"},
	} {
		root := hostDir(t)
		hostSettings(t, root, []byte(`{"selection":"statistical"`+c.field+`}`))
		h := runHost(t, nativeHost(t), root, quickPack(t, quickWords()))
		r := exchange(t, h.c, ipc.Envelope{Op: ipc.OpOpen, Kind: "cangjie"})
		if snap := h.keys(r.Session, split("yrhihv")...); (snap.Commit == "謝") != (c.want == "true") {
			t.Errorf("%s：送出 %q", c.field, snap.Commit)
		}
		got, reported := exchange(t, h.c, ipc.Envelope{Op: ipc.OpHealth}).Info["guess_auto_commit"]
		if reported != (filepath.Base(os.Getenv("ZC_NATIVE_BIN")) == "native-zigen") || reported && got != c.want { // 只有靈犀字根回報
			t.Errorf("%s：health %q，應為 %q", c.field, got, c.want)
		}
		h.keys(r.Session, "Escape")
		h.op("drain")
		h.wait()
	}
}
