//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/zigen"
)

// d「木」有對應的字，後面有四個更長的字，其中「麥」有兩個碼。猜錯碼的字另有「杳」（da 打錯成 dq）。
// e 沒有對應的字，「法」佔 0.7 以下，「水」開頭的其他字分掉其餘。h 只有一個更長的字。y 有符號碼。
var aheadCodes = map[rune][]string{
	'木': {"d"}, '麵': {"dabc"}, '杏': {"dr"}, '林': {"dd"}, '麥': {"db", "dbbb"}, '禾': {"hd"},
	'法': {"egi"}, '江': {"em"}, '河': {"emnr"}, '湖': {"ejrb"}, '日': {"a"}, '旦': {"am"},
	'謝': {"yrhhi"}, '言': {"yrr"}, '★': {"yyyab"}, '〡': {"yyyac"}, '。': {"zxab"}, '※': {"dx"},
	'早': {"aj"}, '晶': {"aaa"}, '牛': {"hq"},
	// vb 有對應的字、更長的字和差一碼的字，「呢」兩種都是。vn 只有更長的字，也沒有差一碼的字。
	'吧': {"vb"}, '呢': {"vbk"}, '嗎': {"vbkk"}, '啊': {"vc"}, '齉': {"xnhhh"},
	'肉': {"obo"},
	// p 有兩個剛好對應的字。
	'心': {"p"}, '忄': {"p"}, '必': {"pff"},
	// ks 有四個剛好對應的字、四個更長的字和五個差一碼的字，超過一頁。⺀、々 是部首與符號，不猜。
	'甲': {"ks"}, '乙': {"ks"}, '丙': {"ks"}, '丁': {"ks"}, '戊': {"ksf"}, '己': {"ksg"}, '庚': {"ksi"}, '辛': {"kst"},
	'壬': {"kt"}, '癸': {"ku"}, '子': {"kf"}, '丑': {"kg"}, '寅': {"ki"}, '⺀': {"ksu"}, '々': {"ksk"},
}

var aheadProbs = map[string]float64{
	"木": 4e-3, "麵": 1e-3, "杏": 5e-4, "林": 3e-3, "麥": 2e-3, "禾": 1e-3, "法": 6e-3, "江": 2e-3, "河": 1.5e-3, "湖": 5e-4,
	"日": 1e-3, "旦": 1e-4, "早": 9e-3, "晶": 1e-4, "謝": 1e-3, "言": 1e-4, "★": 1e-1, "〡": 1e-1, "。": 1e-1, "※": 1e-1, "牛": 1e-3, "吧": 1e-4, "呢": 1e-3, "嗎": 2e-4, "啊": 5e-3, "齉": 1e-5, "肉": 1e-3,
	"心": 3e-3, "忄": 1e-3, "必": 2e-3,
	"甲": 9e-4, "乙": 8e-4, "丙": 7e-4, "丁": 6e-4, "戊": 2e-3, "己": 1e-3, "庚": 9e-4, "辛": 8e-4,
	"壬": 5e-4, "癸": 4e-4, "子": 3e-4, "丑": 2e-4, "寅": 1e-4, "⺀": 1e-1, "々": 1e-1,
}

func aheadSession(t *testing.T, preset, kind string, flags int, style ...int) *sessionBox {
	t.Helper()
	return aheadSessionWith(t, preset, kind, flags, nil, style...)
}

// phrases 是語言模型另外有的詞，給中文補全用。
func aheadSessionWith(t *testing.T, preset, kind string, flags int, phrases map[string]float64, style ...int) *sessionBox {
	t.Helper()
	sys := lm.NewMem()
	var words []lexicon.Entry
	for w, p := range aheadProbs {
		words = append(words, lexicon.Entry{Surface: w})
		sys.SetUni(w, p)
	}
	sys.SetBi("肉", "麵", .3)
	sys.SetBi("肉", "忄", .3)
	for w, p := range phrases {
		sys.SetUni(w, p)
	}
	lex, err := lexicon.Build(zigen.Chars(words, aheadCodes, nil, func(w string) float64 { return aheadProbs[w] }))
	if err != nil {
		t.Fatal(err)
	}
	model, err := lm.BuildCompact(sys.Entries())
	if err != nil {
		t.Fatal(err)
	}
	quick, err := lexicon.Build(zigen.Entries(words, map[rune][]string{'麵': {"dc"}, '林': {"dd"}}))
	if err != nil {
		t.Fatal(err)
	}
	empty, err := lexicon.Build(nil)
	if err != nil {
		t.Fatal(err)
	}
	data, manifest := writeFixture(t, empty, model)
	dataJSON(t, data, manifest)
	if err := zigen.Write(filepath.Join(data, zigen.Dir), map[string]*lexicon.Compact{"quick.bin": quick, "cangjie.bin": lex}); err != nil {
		t.Fatal(err)
	}
	p, ok := inputstyle.Get(preset)
	if !ok {
		t.Fatalf("沒有操作習慣 %s", preset)
	}
	bits := styleBits(p.Behavior, flags)
	for _, b := range style {
		bits |= b
	}
	e := connectEngine(t, startStyledIPC(t, data, flags, filepath.Join(t.TempDir(), "user.json"), p, bits))
	return &sessionBox{engine: e, id: e.openKind(kind).Session}
}

// 目前候選的每一頁。
func (s *sessionBox) allPages() []proto.CandidateItem {
	s.engine.Helper()
	if s.last.Candidates == nil {
		return nil
	}
	items := slices.Clone(s.last.Candidates.Items)
	for range s.last.Candidates.Pages - 1 {
		snap := s.key("PageDown")
		if snap.Candidates == nil {
			s.engine.Fatal("翻頁後候選不見了")
		}
		items = append(items, snap.Candidates.Items...)
	}
	return items
}

func (s *sessionBox) clearCode() {
	s.engine.Helper()
	for range 3 {
		if !s.composing() {
			return
		}
		s.key(proto.KeyEscape)
	}
	if s.composing() {
		s.engine.Fatal("按 Esc 清不掉組字")
	}
}

func (s *sessionBox) confirmCode(code, want string) {
	s.engine.Helper()
	s.typeKeys(code)
	s.wantCommit(" ", want)
	s.confirm()
}

// 猜測後面的字根碼由 TestCangjieGuessesWrongCode 核對，這裡只看是哪一種。
func aheadNote(note string) string {
	kind, _, _ := strings.Cut(note, " ")
	return kind
}

// 打完 code 後的候選與附註（字|附註），以及反白的位置，沒有候選時是 -2。
func (s *sessionBox) wantAhead(code string, highlight int, want ...string) {
	s.engine.Helper()
	snap := s.typeKeys(code)
	var got []string
	at := -2
	if snap.Candidates != nil {
		at = snap.Candidates.Highlight
		for _, it := range s.allPages() {
			got = append(got, it.Text+"|"+aheadNote(it.Note))
		}
	}
	if !slices.Equal(got, want) || len(want) > 0 && at != highlight || snap.Commit != "" || snap.Bell {
		s.engine.Errorf("%s 的候選 %q、反白 %d、送出 %q，應為 %q、反白 %d", code, got, at, snap.Commit, want, highlight)
	}
}

func (s *sessionBox) afterBeef() {
	s.engine.Helper()
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	s.confirmCode("hq", "牛")
	s.confirmCode("obo", "肉")
}

func TestZigenAheadLists(t *testing.T) {
	for _, preset := range quickPresets {
		t.Run(preset, func(t *testing.T) {
			s := aheadSession(t, preset, "cangjie", ipcGuessAhead)
			// 對應的字在前，最多三個，照字頻排。同一個字只列一次，符號（※）不列。第一碼不猜錯碼。
			s.wantAhead("d", 0, "木|", "林|", "麥|", "麵|")
			s.clearCode()
			// 猜錯碼的字接在猜字後面，已經猜過的不重複。da 沒有對應的字，只列猜字。
			s.wantAhead("eg", -1, "法|Tab")
			s.clearCode()
			s.wantAhead("em", 0, "江|", "河|", "旦|猜測")
			s.clearCode()
			s.wantAhead("yrr", 0, "言|")
			s.clearCode()
			s.wantAhead("vb", 0, "吧|", "呢|Tab", "嗎|", "啊|猜測", "麥|猜測")
			s.clearCode()
			s.wantAhead("db", 0, "麥|", "※|猜測", "木|猜測", "林|猜測", "杏|猜測", "吧|猜測")
			s.clearCode()
			s.wantAhead("da", -1, "麵|Tab")
			s.clearCode()
			// 對應的字與更長的碼是同一個字時，只算對應的字。
			s.wantAhead("dbb", -1, "麥|Tab")
			s.clearCode()
			// 9000/10200 超過七成。
			s.wantAhead("a", 0, "日|", "早|Tab", "旦|", "晶|")
			s.clearCode()
			// 沒有對應的字：法 6/10，沒超過七成，不標示，也不反白。湖是第四個，不列。
			s.wantAhead("e", -1, "法|", "江|", "河|")
			s.clearCode()
			// z 與 yyy 開頭是符號，不猜，也不算進把握：1000/1100。
			s.wantAhead("y", -1, "謝|Tab", "言|")
			s.clearCode()
			s.wantAhead("yy", -2)
			s.clearCode()
			s.wantAhead("z", -2)
			s.clearCode()
			// 滿五碼不猜。
			s.wantAhead("yrhh", -1, "謝|Tab")
			s.clearCode()
			s.wantAhead("yrhhi", 0, "謝|")
		})
	}
}

func TestZigenAheadFollowsContext(t *testing.T) {
	s := aheadSession(t, "0c", "cangjie", ipcGuessAhead)
	s.afterBeef()
	s.wantAhead("d", 0, "木|", "麵|Tab", "林|", "麥|")
	s.wantCommit("Tab", "麵")
	if s.last.Notices != nil {
		t.Errorf("收下猜字後提示 %q", s.last.Notices)
	}
	// 剛好對應的字有兩個時，Tab 也看前文，空白照固定順序。
	s.send(proto.Request{Type: proto.Context, On: true, ContextID: s.last.ContextID})
	s.confirmCode("zxab", "。")
	s.afterBeef()
	s.wantAhead("p", 0, "心|", "忄|", "必|")
	s.wantCommit("Tab", "忄")
	// 換句後照字頻。
	s.send(proto.Request{Type: proto.Context, On: true, ContextID: s.last.ContextID})
	s.confirmCode("zxab", "。")
	s.wantAhead("d", 0, "木|", "林|", "麥|", "麵|")
}

// 有對應的字時，除了 Tab 與編號，其他按鍵和關閉時相同。
func TestZigenAheadKeysWithWord(t *testing.T) {
	s := aheadSession(t, "0c", "cangjie", ipcGuessAhead)
	for _, c := range []struct{ key, want string }{
		{" ", "木"}, {proto.KeyEnter, "木"}, {",", "木，"}, {"1", "木"}, {"2", "林"}, {"KP4", "麵"}, {"Tab", "木"},
	} {
		s.typeKeys("d")
		s.wantCommit(c.key, c.want)
	}
	s.typeKeys("d")
	s.press("Down")
	s.wantCommit(" ", "林")
	// 反白移走後 Tab 還是收下最可能的字。
	s.typeKeys("d")
	s.press("Down", "Down")
	s.wantCommit("Tab", "木")
	s.typeKeys("d")
	s.send(proto.Request{Type: proto.Select, Index: 2})
	if s.last.Commit != "麥" || s.composing() {
		t.Errorf("滑鼠選猜字送出 %q", s.last.Commit)
	}
	s.typeKeys("d")
	if snap := s.send(proto.Request{Type: proto.Toggle}); snap.Commit != "木" {
		t.Errorf("切換英文送出 %q", snap.Commit)
	}
	s.send(proto.Request{Type: proto.Toggle})
	// 退格回到上一碼的清單，Esc 清掉。
	s.wantAhead("da", -1, "麵|Tab")
	s.press(proto.KeyBackspace)
	if got := itemTexts(s.last); !slices.Equal(got, []string{"木", "林", "麥", "麵"}) || s.last.Candidates.Highlight != 0 {
		t.Errorf("退格後的候選 %q", got)
	}
	s.press(proto.KeyEscape)
	if s.composing() || s.last.Candidates != nil {
		t.Error("Esc 沒有清掉")
	}
	// 打完整個碼照舊。
	s.typeKeys("dabc")
	s.wantCommit(" ", "麵")
	// 有對應的字、沒有更長的碼時，Tab 也送出對應的字。
	s.typeKeys("dr")
	s.wantCommit("Tab", "杏")
	// 沒有字的碼按 Tab 不動。
	before := s.typeKeys("dq").Text()
	if snap := s.key("Tab"); snap.Commit != "" || snap.Text() != before || snap.Bell {
		t.Errorf("沒有字的碼按 Tab：%+v", snap)
	}
}

// 只有猜字時，空白、Enter、標點、切換英文照「碼沒有字」的規則。
func TestZigenAheadKeysWithoutWord(t *testing.T) {
	s := aheadSession(t, "0c", "cangjie", ipcGuessAhead)
	off := aheadSession(t, "0c", "cangjie", 0)
	s.typeKeys("em")
	s.press(proto.KeyEscape)
	// 空白只列猜錯碼的字，後續和關閉時相同。退格後猜字再出現。
	for _, code := range []string{"da", "yr"} {
		s.typeKeys(code)
		off.typeKeys(code)
		a, b := s.key(" "), off.key(" ")
		if a.Commit != "" || !slices.Equal(itemTexts(a), itemTexts(b)) || a.Candidates == nil || a.Candidates.Highlight != 0 || aheadNote(a.Candidates.Items[0].Note) != "猜測" {
			t.Errorf("%s 按空白：%+v，關閉時 %+v", code, a.Candidates, b.Candidates)
		}
		if snap := s.key("Tab"); snap.Commit != "" || snap.Candidates == nil {
			t.Errorf("列出猜錯碼的字後 Tab：%+v", snap)
		}
		s.wantCommit(" ", itemTexts(b)[0])
		off.press(proto.KeyEscape)
	}
	s.typeKeys("em")
	s.press(proto.KeyBackspace)
	s.press(" ")
	s.press(proto.KeyEscape)
	// 猜不到時響鈴，猜字還在。
	s.typeKeys("xn")
	if snap := s.key(" "); !snap.Bell || snap.Commit != "" || !slices.Equal(itemTexts(snap), []string{"齉"}) || snap.Candidates.Highlight != -1 {
		t.Errorf("猜不到錯碼時：%+v %+v", snap, snap.Candidates)
	}
	s.press(proto.KeyEscape)
	for _, k := range []string{",", "Delete", "PageDown", "PageUp", "BackTab"} {
		s.typeKeys("e")
		if snap := s.key(k); snap.Commit != "" || snap.Text() != "水" || !snap.Handled || snap.Candidates.Highlight != -1 {
			t.Errorf("按 %q：%+v %+v", k, snap, snap.Candidates)
		}
		s.press(proto.KeyEscape)
	}
	s.typeKeys("e")
	s.wantCommit(proto.KeyEnter, "e")
	s.typeKeys("e")
	if snap := s.send(proto.Request{Type: proto.Toggle}); snap.Commit != "e" {
		t.Errorf("切換英文送出 %q", snap.Commit)
	}
	s.send(proto.Request{Type: proto.Toggle})
	for _, c := range []struct{ key, want string }{{"Tab", "法"}, {"1", "法"}, {"3", "河"}, {"KP2", "江"}} {
		s.typeKeys("e")
		s.wantCommit(c.key, c.want)
	}
	// 方向鍵移到猜字後，空白與 Enter 送出，標點與切換英文仍照沒有字的規則。
	for _, c := range []struct {
		move []string
		key  string
		want string
	}{
		{[]string{"Down"}, " ", "法"}, {[]string{"Down", "Down"}, proto.KeyEnter, "江"}, {[]string{"Up"}, " ", "河"},
		{[]string{"End"}, " ", "河"}, {[]string{"Home"}, " ", "法"}, {[]string{"Down", "Down"}, "Tab", "法"},
	} {
		s.typeKeys("e")
		s.press(c.move...)
		if s.last.Commit != "" || s.last.Candidates.Highlight < 0 {
			t.Errorf("按 %q 後 %+v", c.move, s.last.Candidates)
		}
		s.wantCommit(c.key, c.want)
	}
	s.typeKeys("e")
	s.press("Down")
	if snap := s.key(","); snap.Commit != "" || !snap.Bell {
		t.Errorf("移到猜字後按標點：%+v", snap)
	}
	// 接著打字根時重新列，不留反白。
	if snap := s.key("m"); snap.Candidates.Highlight != 0 || itemTexts(snap)[0] != "江" {
		t.Errorf("接著打 m：%+v", snap.Candidates)
	}
	s.press(proto.KeyBackspace)
	if s.last.Candidates.Highlight != -1 {
		t.Errorf("退格後反白 %d", s.last.Candidates.Highlight)
	}
	s.press(proto.KeyEscape)
	if s.composing() {
		t.Error("Esc 沒有清掉")
	}
}

// 含 * 的碼與速成都和關閉時相同。
func TestZigenAheadLeavesWildcardAndQuick(t *testing.T) {
	same := func(kind, lead string, keys ...string) {
		t.Helper()
		on, off := aheadSession(t, "0c", kind, ipcGuessAhead), aheadSession(t, "0c", kind, 0)
		on.typeKeys(lead)
		off.typeKeys(lead)
		for _, k := range keys {
			a, b := on.key(k), off.key(k)
			a.Revision, b.Revision = 0, 0
			if !reflect.DeepEqual(a, b) {
				t.Fatalf("%s %s 按 %q：%+v %+v，關閉時 %+v %+v", kind, lead, k, a, a.Candidates, b, b.Candidates)
			}
		}
	}
	same("cangjie", "d", "*", "Tab", "c", "Tab", proto.KeyBackspace, "Down", " ")
	same("quick", "", "d", "d", "Tab", "d", "c", "Down", " ", proto.KeyEnter)
}

// 行列、大易、靈米與匯入的碼表開啟時也不變。
func TestZigenAheadLeavesTables(t *testing.T) {
	for kind, open := range map[string]func(t *testing.T, flags int) *sessionBox{
		"array": func(t *testing.T, flags int) *sessionBox { return builtinSession(t, "array", "0c", flags) },
		"dayi":  func(t *testing.T, flags int) *sessionBox { return builtinSession(t, "dayi", "0c", flags) },
		"lingmi": func(t *testing.T, flags int) *sessionBox {
			return tableSession(t, "lingmi", "0c", flags, defaultTable())
		},
		"table": func(t *testing.T, flags int) *sessionBox {
			return tableSession(t, "table", "0c", flags, defaultTable())
		},
	} {
		t.Run(kind, func(t *testing.T) {
			on, off := open(t, ipcGuessAhead), open(t, 0)
			for _, k := range []string{"a", "Tab", "b", "Tab", " ", "b", "a", "Tab", "1", proto.KeyBackspace, "a", "Down", "Tab", " ", "a", "b", ","} {
				a, b := on.key(k), off.key(k)
				a.Revision, b.Revision = 0, 0
				if !reflect.DeepEqual(a, b) {
					t.Fatalf("按 %q：%+v %+v，關閉時 %+v %+v", k, a, a.Candidates, b, b.Candidates)
				}
			}
		})
	}
}

// 符號碼不先猜，打完的碼按 Tab 送出對應的符號，和空白相同。
func TestZigenAheadSymbolCodes(t *testing.T) {
	s := aheadSession(t, "0c", "cangjie", ipcGuessAhead)
	for _, code := range []string{"z", "zx", "yyy"} {
		if snap := s.typeKeys(code); snap.Candidates != nil {
			t.Errorf("%s 列出 %q", code, itemTexts(snap))
		}
		if snap := s.key("Tab"); snap.Commit != "" || !s.composing() {
			t.Errorf("%s 按 Tab：%+v", code, snap)
		}
		s.clearCode()
	}
	for code, want := range map[string]string{"zxab": "。", "yyyab": "★", "yyyac": "〡"} {
		for _, k := range []string{"Tab", " "} {
			s.typeKeys(code)
			s.wantCommit(k, want)
		}
	}
}

// 候選超過一頁時，翻頁後 Tab 仍送出最可能的字，編號照該頁。
func TestZigenAheadPages(t *testing.T) {
	s := aheadSession(t, "0c", "cangjie", ipcGuessAhead)
	s.wantAhead("ks", 0, "甲|", "乙|", "丙|", "丁|", "戊|", "己|", "庚|",
		"⺀|猜測", "々|猜測", "辛|猜測", "壬|猜測", "癸|猜測", "子|猜測", "丑|猜測", "寅|猜測")
	s.clearCode()
	for _, c := range []struct{ key, want string }{{"Tab", "戊"}, {"5", "寅"}} {
		s.typeKeys("ks")
		if snap := s.key("PageDown"); snap.Candidates == nil || !slices.Equal(itemTexts(snap), []string{"壬", "癸", "子", "丑", "寅"}) {
			t.Fatalf("第二頁 %+v", snap.Candidates)
		}
		s.wantCommit(c.key, c.want)
	}
}

// 只有先猜的字時可以用滑鼠點選。沒有那個編號時不送字，候選還在。
func TestZigenAheadSelectWithoutWord(t *testing.T) {
	s := aheadSession(t, "0c", "cangjie", ipcGuessAhead)
	s.typeKeys("e")
	if snap := s.send(proto.Request{Type: proto.Select, Index: 1}); snap.Commit != "江" || s.composing() {
		t.Errorf("點選第二個：%+v", snap)
	}
	s.typeKeys("e")
	for _, k := range []string{"4", "0"} {
		if snap := s.key(k); snap.Commit != "" || snap.Text() != "水" || !snap.Handled || !slices.Equal(itemTexts(snap), []string{"法", "江", "河"}) {
			t.Errorf("按 %s：%+v %+v", k, snap, snap.Candidates)
		}
	}
	s.wantCommit("Tab", "法")
}

func TestZigenAheadSimplified(t *testing.T) {
	s := aheadSession(t, "0c", "cangjie", ipcGuessAhead)
	s.send(proto.Request{Type: proto.OutputSimplified, On: true})
	s.afterBeef()
	s.typeKeys("d")
	s.wantCommit("Tab", "面")
}

// 連按兩次 Backspace 清除整個碼；自動送出猜測後，只清新的碼，不刪剛送出的字。
func TestZigenAheadWithDoubleBackspace(t *testing.T) {
	guessCommit(t, true)
	s := aheadSession(t, "0c", "cangjie", ipcGuessAhead|ipcDoubleBackspace)
	s.typeKeys("dab")
	s.erase("木日", true)
	if got := itemTexts(s.last); !slices.Equal(got, []string{"麵"}) {
		t.Errorf("刪一碼後的候選 %q", got)
	}
	s.erase("", true)
	s.erase("", true)
	s.erase("", false)
	s.typeKeys("yrhhx")
	s.wantNext("d", "木")
	s.erase("", true)
	s.erase("", true)
}

// 一次只猜一個字：不論有沒有把握都不提示中文補全，Tab 收下最可能的字，剛好對應的字也算在內。
func TestZigenAheadWithoutCompletion(t *testing.T) {
	s := aheadSessionWith(t, "0c", "cangjie", ipcGuessAhead, map[string]float64{"日子": .05, "木瓜": .05})
	for _, c := range []struct {
		code, tab string
		want      []string
	}{
		{"a", "早", []string{"日|", "早|Tab", "旦|", "晶|"}},
		{"d", "木", []string{"木|", "林|", "麥|", "麵|"}},
	} {
		s.wantAhead(c.code, 0, c.want...)
		if s.last.Suggestion != "" {
			t.Errorf("%s 提示補全 %q", c.code, s.last.Suggestion)
		}
		s.wantCommit("Tab", c.tab)
	}
	// 關掉先猜字，補全不變。
	off := aheadSessionWith(t, "0c", "cangjie", 0, map[string]float64{"日子": .05})
	if off.typeKeys("a"); off.last.Suggestion != "日子" {
		t.Errorf("關閉先猜字時補全提示 %q", off.last.Suggestion)
	}
}

func TestZigenAheadSurvivesRandomKeys(t *testing.T) {
	keys := []string{"d", "a", "b", "e", "m", "y", "h", "*", " ", "1", "2", "3", ",", "Tab", "Tab", "PageDown", "Down", "Up", "Left", "Right", "Home", "End",
		proto.KeyBackspace, proto.KeyEscape, proto.KeyEnter}
	for i, preset := range quickPresets {
		s := aheadSession(t, preset, "cangjie", ipcGuessAhead)
		r := rand.New(rand.NewPCG(3, uint64(i)))
		for range 3000 {
			switch x := r.IntN(100); {
			case x < 95:
				s.key(keys[r.IntN(len(keys))])
			case x < 99:
				s.send(proto.Request{Type: proto.Select, Index: r.IntN(4)})
			default:
				s.send(proto.Request{Type: proto.Toggle})
			}
		}
		s.send(proto.Request{Type: proto.Cancel})
		s.send(proto.Request{Type: proto.Mode})
		s.typeKeys("d")
		s.wantCommit(" ", "木")
	}
}

// 先猜字的候選不算猜測錯碼：再打字根是接著打同一個字。
func TestZigenAheadWithGuessCommit(t *testing.T) {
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
	// 打滿的錯碼照樣送出，新的字根馬上有先猜的字。
	s.wantAhead("yrhhx", 0, "謝|猜測")
	if s.wantNext("d", "木"); !slices.Equal(itemTexts(s.last), []string{"木", "林", "麥", "麵"}) {
		t.Errorf("下一個字的候選 %q", itemTexts(s.last))
	}
}

// 前文是引擎剛送出的字。打到一半取消再重打，猜字要一樣。
func TestZigenAheadAfterCancel(t *testing.T) {
	for _, cancel := range []string{proto.KeyEscape, proto.KeyBackspace} {
		s := aheadSession(t, "0c", "cangjie", ipcGuessAhead)
		s.afterBeef()
		for i := range 3 {
			if got := itemTexts(s.key("d")); !slices.Equal(got[:2], []string{"木", "麵"}) {
				t.Errorf("%s 取消 %d 次後 %q", cancel, i, got)
			}
			s.press(cancel)
		}
	}
}

// 私密輸入框與關掉依前文選字時，猜字照字頻，不看前文。
func TestZigenAheadWithoutContext(t *testing.T) {
	none := []string{"木", "林", "麥", "麵"}
	s := aheadSession(t, "0c", "cangjie", ipcGuessAhead)
	s.afterBeef()
	if got := itemTexts(s.send(proto.Request{Type: proto.Key, Key: "d", Private: true})); !slices.Equal(got, none) {
		t.Errorf("私密輸入框 %q", got)
	}
	s = aheadSession(t, "0c", "cangjie", ipcGuessAhead, ipcDocumentContextOff)
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	for _, w := range []struct{ code, text string }{{"hq", "牛"}, {"obo", "肉"}} {
		s.typeKeys(w.code)
		s.wantCommit(" ", w.text)
	}
	if got := itemTexts(s.key("d")); !slices.Equal(got, none) {
		t.Errorf("關掉依前文選字 %q", got)
	}
}

// settings.json 的 guess_ahead 會傳到引擎，並由 health 回報。
func TestZigenAheadSetting(t *testing.T) {
	for _, c := range []struct{ field, want string }{
		{`,"guess_ahead":true`, "true"}, {`,"guess_ahead":false`, "false"}, {"", "false"}, {`,"guess_ahead":1`, "false"},
	} {
		root := hostDir(t)
		hostSettings(t, root, []byte(`{"selection":"statistical"`+c.field+`}`))
		h := runHost(t, nativeHost(t), root, quickPack(t, quickWords()))
		r := exchange(t, h.c, ipc.Envelope{Op: ipc.OpOpen, Kind: "cangjie"})
		if snap := h.keys(r.Session, "y", "r"); product.Zigen && (snap.Candidates != nil) != (c.want == "true") {
			t.Errorf("%s：候選 %+v", c.field, snap.Candidates)
		}
		if got, ok := h.op("health").Info["guess_ahead"]; (ok || product.Zigen) && got != c.want {
			t.Errorf("%s：health %q，應為 %q", c.field, got, c.want)
		}
		h.keys(r.Session, "Escape")
		h.op("drain")
		h.wait()
	}
}
