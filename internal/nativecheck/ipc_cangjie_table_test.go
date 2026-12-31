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

func TestCangjieRealTable(t *testing.T) {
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
				if x.Commit != y.Commit || x.Commit == "" && (y.Bell != x.Bell || !y.Bell && !slices.Equal(texts(x), texts(y))) {
					t.Errorf("%s 按空白：開啟 %q %q，關閉 %q %q", code, y.Commit, texts(y), x.Commit, texts(x))
				}
				on.press(proto.KeyEscape)
				on.press(proto.KeyEscape)
				if len(ahead) > 0 {
					// 顯示中文補全提示時 Tab 收下補全。
					want := ahead[0]
					if snap := on.typeKeys(code); snap.Suggestion != "" {
						want = snap.Suggestion
					}
					if snap := on.key("Tab"); snap.Commit != want {
						t.Errorf("%s 按 Tab 送出 %q，應為 %s", code, snap.Commit, want)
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

func texts(s proto.Snapshot) []string {
	if s.Candidates == nil {
		return nil
	}
	return itemTexts(s)
}

// 每鍵從送出到收到回覆的時間，含行程間通訊。打的碼取全表平均間隔，前文跟著送出的字累積。
func TestCangjieRealLatency(t *testing.T) {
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

// 常見的字串。預期值由 0c-zigen 的 decode.Context 算出；sure 是第一個猜字的把握超過七成。
var cangjieSentences = []struct {
	left, code, want string
	sure             bool
}{
	{"牛肉", "j", "麵", true}, {"牛肉", "d", "麵", true}, {"台北車", "y", "站", true}, {"我想喝咖", "r", "啡", true}, {"珍珠奶", "t", "茶", true},
	{"對不", "g", "起", true}, {"高速公", "r", "路", true}, {"便利商", "i", "店", true}, {"手機沒", "m", "電", true},
	{"開會時", "a", "間", true}, {"好久不", "b", "見", true}, {"新年快", "v", "樂", true}, {"打電", "y", "話", true},
	{"洗衣", "d", "機", true}, {"筆記型電", "b", "腦", true}, {"冰淇", "e", "淋", true},
	{"生日快", "p", "快", false}, {"天氣很", "q", "擔", false}, {"電視", "r", "品", false},
}

func TestCangjieRealSentences(t *testing.T) {
	data, codes := cangjieData(t)
	s := realCangjie(t, data, ipcGuessAhead)
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	for i, c := range cangjieSentences {
		got := s.withLeft(c.left, c.code, proto.KeyEscape)
		at := 0
		for at < len(got) && codes[c.code][strings.Split(got[at], "|")[0]] {
			at++
		}
		// 前文只經 left 給時，補全看不到，可能同時提示「卜」開頭的詞，這時不標 Tab。
		note := ""
		if c.sure && s.typeKeys(c.code).Suggestion == "" {
			note = "Tab"
		}
		s.press(proto.KeyEscape)
		t.Logf("%s＋%s：%q", c.left, c.code, got)
		if at >= len(got) || got[at] != c.want+"|"+note {
			t.Errorf("%s＋%s 的候選 %q，第一個猜字應為 %s|%s", c.left, c.code, got, c.want, note)
		}
		// 後一句不受前一句影響，中間隔著標點或換行。
		before := cangjieSentences[(i+1)%len(cangjieSentences)].left
		for _, sep := range []string{"，", "。", "\n"} {
			if again := s.withLeft(before+sep+c.left, c.code, proto.KeyBackspace); !slices.Equal(again, got) {
				t.Errorf("%s 接在 %q 後面時候選 %q，應為 %q", c.left, before+sep, again, got)
			}
		}
	}
	// 輸出簡體字時 App 裡的前文是簡體。
	s.send(proto.Request{Type: proto.OutputSimplified, On: true})
	for _, c := range []struct{ left, code, want string }{
		{"台北车", "y", "站"}, {"对不", "g", "起"}, {"手机没", "m", "電"}, {"开会时", "a", "間"}, {"打电", "y", "話"}, {"笔记型电", "b", "腦"}, {"牛肉", "j", "麵"},
	} {
		if got := s.withLeft(c.left, c.code, proto.KeyEscape); !slices.ContainsFunc(got, func(g string) bool { return strings.HasPrefix(g, c.want+"|") }) {
			t.Errorf("簡體 %s＋%s 的候選 %q，應有 %s", c.left, c.code, got, c.want)
		}
	}
}

// 逐字送出、外殼確認過前文時，補全和先猜字看同一段前文。
func TestCangjieRealTypedContext(t *testing.T) {
	data, codes := cangjieData(t)
	codeOf := func(word string) string {
		best := ""
		for code, words := range codes {
			if words[word] && code[0] != 'z' && (best == "" || code < best) {
				best = code
			}
		}
		return best
	}
	s := realCangjie(t, data, ipcGuessAhead)
	for _, c := range []struct{ left, code, want string }{{"打電", "y", "話"}, {"台北車", "y", "站"}, {"牛肉", "d", "麵"}} {
		s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
		for _, w := range c.left {
			code := codeOf(string(w))
			snap := s.typeKeys(code)
			at := slices.Index(texts(snap), string(w))
			if at < 0 {
				t.Fatalf("%s 沒有列出 %c", code, w)
			}
			s.send(proto.Request{Type: proto.Select, Index: at})
			s.confirm()
		}
		left := c.left
		snap := s.send(proto.Request{Type: proto.Key, Key: c.code, Left: &left})
		t.Logf("%s＋%s：%q，補全 %q", c.left, c.code, texts(snap), snap.Suggestion)
		if snap.Suggestion != "" {
			t.Errorf("%s＋%s 不該提示補全 %q", c.left, c.code, snap.Suggestion)
		}
		s.wantCommit("Tab", c.want)
		s.press(",") // 換句
	}
}

// issue 5 的例子：「聽」SGJWP 漏打 P，按過空白再補打，算下一個字的第一碼。
func TestCangjieRealGuessCommit(t *testing.T) {
	data, codes := cangjieData(t)
	if !codes["sgjwp"]["聽"] || len(codes["sgjw"]) > 0 {
		t.Fatalf("sgjwp %v、sgjw %v", codes["sgjwp"], codes["sgjw"])
	}
	guessCommit(t, true)
	eraseWithin(t, 200)
	for _, flags := range []int{0, ipcGuessAhead} {
		s := realCangjie(t, data, flags)
		s.typeKeys("sgjw ")
		if got := s.wantNext("p", "心"); got != "聽" {
			t.Errorf("送出 %q", got)
		}
		s.wantErase("", true)
		s.wantErase("", true)
		s.wantErase("", false)
		// 打滿五碼，最後一碼打錯。
		s.typeKeys("sgjwo")
		if got := s.wantNext("p", "心"); got != "聽" {
			t.Errorf("打滿時送出 %q", got)
		}
	}
}
