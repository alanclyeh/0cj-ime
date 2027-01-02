//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 用出貨的字典跑整張碼表，要設 ZC_CANGJIE_DATA=<資料目錄的絕對路徑>。
// 另設 ZC_CANGJIE_DUMP=<目錄> 會寫下猜字關閉時每個碼的候選與按鍵結果，拿兩個版本的輸出來比對。

const cangjieShards = 24 // 測試驅動程式最多跑 60 秒，分成多份

func cangjieData(t *testing.T) (string, map[string]map[string]bool) {
	t.Helper()
	data := os.Getenv("ZC_CANGJIE_DATA")
	if data == "" {
		t.Skip("沒有設 ZC_CANGJIE_DATA")
	}
	raw, err := os.ReadFile(filepath.Join(data, "zigen", "cangjie.bin"))
	if err != nil {
		t.Fatal(err)
	}
	lex, err := lexicon.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]map[string]bool{}
	lex.All(func(e lexicon.Entry) {
		code := zhuyin.Key(e.Reading)
		if codes[code] == nil {
			codes[code] = map[string]bool{}
		}
		codes[code][e.Surface] = true
	})
	return data, codes
}

// 碼表裡每個碼，以及打到一半的每個前段。
func cangjiePrefixes(codes map[string]map[string]bool) []string {
	seen := map[string]bool{}
	for code := range codes {
		for i := range code {
			seen[code[:i+1]] = true
		}
	}
	var out []string
	for p := range seen {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

func realCangjie(t *testing.T, data string, flags int) *sessionBox {
	t.Helper()
	p, _ := inputstyle.Get("0c")
	e := connectEngine(t, startStyledIPC(t, data, flags, filepath.Join(t.TempDir(), "user.json"), p, styleBits(p.Behavior, flags)))
	return &sessionBox{engine: e, id: e.openKind("cangjie").Session}
}

func TestZigenCangjieRealTable(t *testing.T) {
	data, codes := cangjieData(t)
	prefixes, dump := cangjiePrefixes(codes), os.Getenv("ZC_CANGJIE_DUMP")
	t.Logf("%d 個碼，含前段 %d 個", len(codes), len(prefixes))
	longer := map[string]map[string]bool{} // 前段 → 碼更長的字
	for code, words := range codes {
		for i := 1; i < len(code); i++ {
			if longer[code[:i]] == nil {
				longer[code[:i]] = map[string]bool{}
			}
			for w := range words {
				longer[code[:i]][w] = true
			}
		}
	}
	for shard := range cangjieShards {
		t.Run(fmt.Sprint(shard), func(t *testing.T) {
			t.Parallel()
			off, on := realCangjie(t, data, 0), realCangjie(t, data, ipcGuessAhead)
			var out strings.Builder
			guessed := 0
			for i := shard; i < len(prefixes); i += cangjieShards {
				code := prefixes[i]
				a := off.typeKeys(code)
				b := on.typeKeys(code)
				var exact, typos []string
				if a.Candidates != nil {
					for _, it := range a.Candidates.Items {
						if it.Note == "" {
							exact = append(exact, it.Text)
						} else {
							typos = append(typos, it.Text)
						}
					}
				}
				var got, ahead []string
				highlight := -1
				if b.Candidates != nil {
					highlight = b.Candidates.Highlight
					for j, it := range b.Candidates.Items {
						got = append(got, it.Text)
						if j >= len(exact) && aheadNote(it.Note) != "猜測" {
							ahead = append(ahead, it.Text)
							if !longer[code][it.Text] || codes[code][it.Text] || it.Note != "" && (it.Note != "Tab" || j != len(exact)) {
								t.Errorf("%s 不該猜 %+v", code, it)
							}
						}
					}
				}
				want := append(slices.Clone(exact), ahead...)
				for _, w := range typos {
					if !slices.Contains(ahead, w) {
						want = append(want, w)
					}
				}
				want = want[:min(10, len(want))]
				if len(ahead) > 3 || !slices.Equal(got, want) || b.Candidates != nil && (highlight == 0) != (len(exact) > 0) || a.Text() != b.Text() {
					t.Errorf("%s：開啟 %q 反白 %d，關閉 %q %q", code, got, highlight, exact, typos)
				}
				if len(ahead) > 0 {
					guessed++
				}
				// 空白的結果不變，列出猜錯碼的字也一樣。
				x, y := off.key(" "), on.key(" ")
				if x.Commit != y.Commit || x.Commit == "" && (y.Bell != x.Bell || !y.Bell && !slices.Equal(itemTexts(x), itemTexts(y))) {
					t.Errorf("%s 按空白：開啟 %q %q，關閉 %q %q", code, y.Commit, itemTexts(y), x.Commit, itemTexts(x))
				}
				on.press(proto.KeyEscape)
				on.press(proto.KeyEscape)
				if len(ahead)+len(exact) > 0 {
					if snap := on.typeKeys(code); snap.Suggestion != "" {
						t.Errorf("%s 提示補全 %q", code, snap.Suggestion)
					}
					if snap := on.key("Tab"); !slices.Contains(append(slices.Clone(exact), ahead[:min(1, len(ahead))]...), snap.Commit) {
						t.Errorf("%s 按 Tab 送出 %q，應為 %q 或 %q 的第一個", code, snap.Commit, exact, ahead)
					}
				}
				off.press(proto.KeyEscape)
				off.press(proto.KeyEscape)
				if dump == "" {
					continue
				}
				for _, k := range []string{" ", "2", "Tab", proto.KeyEnter, ",", "Down", proto.KeyBackspace, "*"} {
					snap := off.typeKeys(code)
					for _, key := range []string{"", k, " "} {
						if key != "" {
							snap = off.key(key)
						}
						snap.Revision, snap.ContextID = 0, 0
						raw, err := json.Marshal(snap)
						if err != nil {
							t.Fatal(err)
						}
						fmt.Fprintf(&out, "%s\t%s\t%s\n", code, key, raw)
					}
					off.press(proto.KeyEscape)
					off.press(proto.KeyEscape)
				}
			}
			t.Logf("%d 個前段有猜字", guessed)
			if dump != "" {
				if err := os.WriteFile(filepath.Join(dump, fmt.Sprintf("%02d.tsv", shard)), []byte(out.String()), 0o600); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// 每鍵從送出到收到回覆的時間，含行程間通訊。打的碼取全表平均間隔，前文跟著送出的字累積。
func TestZigenCangjieRealLatency(t *testing.T) {
	data, codes := cangjieData(t)
	prefixes := cangjiePrefixes(codes)
	var full []string
	for _, p := range prefixes {
		if len(codes[p]) > 0 && p[0] != 'z' {
			full = append(full, p)
		}
	}
	for _, flags := range []int{0, ipcGuessAhead} {
		s := realCangjie(t, data, flags)
		s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
		var all []time.Duration
		by := map[int][]time.Duration{}
		for i := range 1500 {
			code := full[i*7919%len(full)]
			for j := range code {
				start := time.Now()
				s.key(code[j : j+1])
				d := time.Since(start)
				all = append(all, d)
				by[j+1] = append(by[j+1], d)
			}
			s.press(" ")
			if s.last.ContextID != 0 {
				s.send(proto.Request{Type: proto.Context, On: true, ContextID: s.last.ContextID})
			}
			if s.composing() { // 閒置時的 Esc 會清掉前文
				s.press(proto.KeyEscape)
			}
			// 每六個字插一個「的」，讓前文常有後續詞最多的字。
			if i%6 == 0 {
				s.typeKeys("hapi")
				s.key(" ")
				s.send(proto.Request{Type: proto.Context, On: true, ContextID: s.last.ContextID})
			}
		}
		show := func(name string, d []time.Duration) time.Duration {
			slices.SortFunc(d, func(a, b time.Duration) int { return cmp.Compare(a, b) })
			p95 := d[len(d)*95/100]
			t.Logf("猜字 %v %s：%d 鍵，中位數 %v，95%% %v，99%% %v，最慢 %v", flags != 0, name, len(d), d[len(d)/2], p95, d[len(d)*99/100], d[len(d)-1])
			return p95
		}
		if p95 := show("全部", all); p95 > 16*time.Millisecond {
			t.Errorf("95%% 的按鍵要在 16 毫秒內，實際 %v", p95)
		}
		for n := 1; n <= 5; n++ {
			show(fmt.Sprintf("第 %d 碼", n), by[n])
		}
	}
}

func codeOf(codes map[string]map[string]bool, word string) string {
	best := ""
	for code, words := range codes {
		if words[word] && code[0] != 'z' && (best == "" || code < best) {
			best = code
		}
	}
	return best
}

// 逐字送出、外殼確認過前文後，第一個猜字是 want 而且標示 Tab；取消重打也一樣。
func TestZigenCangjieRealContext(t *testing.T) {
	data, codes := cangjieData(t)
	s := realCangjie(t, data, ipcGuessAhead)
	for _, c := range []struct{ left, code, want string }{
		{"打電", "y", "話"}, {"台北車", "y", "站"}, {"牛肉", "d", "麵"}, {"珍珠奶", "t", "茶"}, {"新年快", "v", "樂"}, {"筆記型電", "b", "腦"}, {"對不", "g", "起"},
	} {
		s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
		for _, w := range c.left {
			code := codeOf(codes, string(w))
			at := slices.Index(itemTexts(s.typeKeys(code)), string(w))
			if at < 0 {
				t.Fatalf("%s 沒有列出 %c", code, w)
			}
			s.send(proto.Request{Type: proto.Select, Index: at})
			s.confirm()
		}
		for range 3 {
			snap := s.typeKeys(c.code)
			at := slices.IndexFunc(snap.Candidates.Items, func(it proto.CandidateItem) bool { return it.Note == "Tab" })
			if at < 0 || snap.Candidates.Items[at].Text != c.want {
				t.Errorf("%s＋%s：%q，補全 %q", c.left, c.code, itemTexts(snap), snap.Suggestion)
			}
			s.press(proto.KeyEscape)
		}
		s.typeKeys(c.code)
		s.wantCommit("Tab", c.want)
		s.press(",") // 換句
	}
}

// 前文逐字打完，再打下一個字的前 keys 碼（0 是整個碼），按 Tab 只送出這一個字。下、一、人、水是剛好對應的字。
var cangjieTabs = []struct {
	left string
	keys int
	want string
}{
	{"對不", 1, "起"}, {"明天", 2, "下"}, {"牛肉", 1, "麵"}, {"台北車", 1, "站"}, {"珍珠奶", 1, "茶"},
	{"高速公", 1, "路"}, {"便利商", 1, "店"}, {"手機沒", 1, "電"}, {"開會時", 1, "間"}, {"好久不", 1, "見"},
	{"新年快", 1, "樂"}, {"打電", 1, "話"}, {"洗衣", 1, "機"}, {"筆記型電", 1, "腦"}, {"冰淇", 1, "淋"},
	{"生日快", 1, "樂"}, {"我想喝咖", 1, "啡"}, {"沒關", 1, "係"}, {"沒問", 1, "題"}, {"為什", 1, "麼"},
	{"怎麼", 1, "辦"}, {"下星", 1, "期"}, {"星期", 1, "一"}, {"圖書", 1, "館"}, {"計程", 1, "車"},
	{"火車", 1, "站"}, {"捷運", 1, "站"}, {"警察", 1, "局"}, {"垃圾", 1, "桶"}, {"電影", 1, "院"},
	{"身分", 1, "證"}, {"信用", 1, "卡"}, {"天氣預", 1, "報"}, {"大學", 1, "生"}, {"小朋", 1, "友"},
	{"台灣", 1, "人"}, {"我要喝", 1, "水"}, {"不客", 1, "氣"}, {"多少", 1, "錢"}, {"提款", 1, "機"},
	{"電視", 1, "機"}, {"加油", 1, "站"}, {"腳踏", 1, "車"}, {"辛苦", 1, "了"}, {"我要回", 1, "家"},
	// 打完整個碼。
	{"新年", 0, "快"}, {"謝", 0, "謝"}, {"電", 0, "腦"}, {"喜", 0, "歡"}, {"學", 0, "校"},
	{"朋", 0, "友"}, {"時", 0, "間"}, {"公", 0, "園"}, {"漂", 0, "亮"}, {"音", 0, "樂"},
	{"準", 0, "備"}, {"吃", 0, "飯"}, {"工", 0, "作"}, {"星", 0, "期"}, {"覺", 0, "得"},
}

func TestZigenCangjieRealTab(t *testing.T) {
	data, codes := cangjieData(t)
	for _, c := range cangjieTabs {
		s := realCangjie(t, data, ipcGuessAhead)
		s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
		for _, w := range c.left {
			at := slices.Index(itemTexts(s.typeKeys(codeOf(codes, string(w)))), string(w))
			if at < 0 {
				t.Fatalf("沒有列出 %c", w)
			}
			s.send(proto.Request{Type: proto.Select, Index: at})
			s.confirm()
		}
		code := codeOf(codes, c.want)
		if c.keys > 0 {
			code = code[:c.keys]
		}
		hint := s.typeKeys(code).Suggestion
		got := s.key("Tab").Commit
		t.Logf("|%s|%s|%s|%s|", c.left, strings.ToUpper(code), c.want, got)
		if got != c.want || hint != "" {
			t.Errorf("%s＋%s＋Tab 送出 %q，應為 %s，補全 %q", c.left, code, got, c.want, hint)
		}
	}
}
