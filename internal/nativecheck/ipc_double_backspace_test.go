//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// 測試驅動程式讀這個環境變數，0 是關閉。
func eraseWithin(t *testing.T, ms int) {
	t.Helper()
	t.Setenv("ZC_TEST_DOUBLE_BACKSPACE_MS", strconv.Itoa(ms))
}

func (s *sessionBox) wantErase(text string, handled bool) {
	s.engine.Helper()
	if snap := s.key(proto.KeyBackspace); snap.Text() != text || snap.Handled != handled || snap.Commit != "" || snap.Bell {
		s.engine.Fatalf("Backspace 後組字 %q、handled %v、送出 %q，應為 %q、%v", snap.Text(), snap.Handled, snap.Commit, text, handled)
	}
}

func TestDoubleBackspaceClearsCode(t *testing.T) {
	eraseWithin(t, 600)
	for _, preset := range quickPresets {
		t.Run(preset, func(t *testing.T) {
			s := cangjieSession(t, preset, 0)
			// 五碼快按五下剛好清完，第六下才交給程式。
			for range 2 {
				s.typeKeys("yrhhi")
				s.wantErase("卜口竹竹", true)
				for range 4 {
					s.wantErase("", true)
				}
				s.wantErase("", false)
			}
			// 只有一碼時沒有多的可以吃掉。
			s.typeKeys("a")
			s.wantErase("", true)
			s.wantErase("", false)
			// 清掉之後打新的碼，不會被剛才的連按影響。
			s.typeKeys("vnd")
			s.wantErase("女弓", true)
			s.wantErase("", true)
			s.typeKeys("vnd")
			s.wantErase("女弓", true)
			// 中間打過字根就重新算。
			s.typeKeys("d")
			s.wantErase("女弓", true)
			s.wantErase("", true)
			// Esc 照舊一次清掉，之後的 Backspace 交給程式。
			s.typeKeys("vnd")
			if snap := s.key(proto.KeyEscape); snap.Text() != "" || !snap.Handled {
				t.Fatalf("Esc %+v", snap)
			}
			s.wantErase("", false)
		})
	}
}

func TestDoubleBackspaceOff(t *testing.T) {
	eraseWithin(t, 0)
	s := cangjieSession(t, "0c", 0)
	s.typeKeys("vnd")
	s.wantErase("女弓", true)
	s.wantErase("女", true)
	s.wantErase("", true)
	s.wantErase("", false)
}

func TestDoubleBackspaceTimes(t *testing.T) {
	for _, c := range []struct {
		ms   int
		want string
	}{{200, "女"}, {600, ""}} {
		eraseWithin(t, c.ms)
		s := cangjieSession(t, "0c", 0)
		s.typeKeys("vnd")
		s.wantErase("女弓", true)
		time.Sleep(350 * time.Millisecond)
		s.wantErase(c.want, true)
	}
	for _, c := range []struct {
		ms, gap int
		want    string
	}{{100, 40, ""}, {100, 170, "女"}, {250, 150, ""}, {250, 320, "女"}} {
		eraseWithin(t, c.ms)
		s := cangjieSession(t, "0c", 0)
		s.typeKeys("vnd")
		s.wantErase("女弓", true)
		time.Sleep(time.Duration(c.gap) * time.Millisecond)
		s.wantErase(c.want, true)
	}
}

// 清掉之後多按的幾下，觸發時限設得再短也有 0.3 秒；設得更長就照設定。
func TestDoubleBackspaceSpare(t *testing.T) {
	for _, c := range []struct {
		ms, gap int
		kept    bool
	}{{100, 200, true}, {100, 380, false}, {200, 230, true}, {600, 400, true}} {
		eraseWithin(t, c.ms)
		s := cangjieSession(t, "0c", 0)
		s.typeKeys("yrhhi")
		s.wantErase("卜口竹竹", true)
		s.wantErase("", true)
		for range 3 {
			time.Sleep(time.Duration(c.gap) * time.Millisecond)
			s.wantErase("", c.kept)
		}
		s.wantErase("", false)
	}
}

func TestDoubleBackspaceIgnoresShellRequests(t *testing.T) {
	eraseWithin(t, 600)
	s := cangjieSession(t, "0c", 0)
	shell := func() {
		s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
		s.send(proto.Request{Type: proto.Display, Columns: 4})
	}
	s.typeKeys("vnd")
	s.wantErase("女弓", true)
	shell()
	s.wantErase("", true)
	shell()
	s.wantErase("", true)
	s.wantErase("", false)
	// 觸控鍵盤送的是另一種請求。
	s.typeKeys("vnd")
	s.send(proto.Request{Type: proto.Backspace})
	if snap := s.send(proto.Request{Type: proto.Backspace}); snap.Text() != "" || !snap.Handled {
		t.Fatalf("backspace 請求 %+v", snap)
	}
}

func TestDoubleBackspaceWithCandidates(t *testing.T) {
	eraseWithin(t, 600)
	t.Run("忘記的字根", func(t *testing.T) {
		s := cangjieSession(t, "0c", 0)
		s.typeKeys("v*d")
		s.wantErase("女*", true)
		s.wantErase("", true)
		if s.last.Candidates != nil {
			t.Fatal("候選還在")
		}
	})
	t.Run("猜錯碼", func(t *testing.T) {
		s := cangjieSession(t, "0c", 0)
		s.typeKeys("vxd")
		if s.key(" ").Candidates == nil {
			t.Fatal("沒有列出猜測")
		}
		s.wantErase("女難", true)
		s.wantErase("", true)
	})
	t.Run("先猜字", func(t *testing.T) {
		s := aheadSession(t, "0c", "cangjie", ipcGuessAhead)
		s.typeKeys("dab")
		s.wantErase("木日", true)
		if s.last.Candidates == nil {
			t.Fatal("退一碼後猜字不見了")
		}
		s.wantErase("", true)
		if s.last.Candidates != nil {
			t.Fatal("候選還在")
		}
		s.wantErase("", true)
		s.wantErase("", false)
		s.wantAhead("d", 0, "木|", "林|", "麥|", "麵|")
	})
	t.Run("同碼字選到一半", func(t *testing.T) {
		s := builtinSession(t, "array", "0c", 0)
		s.typeKeys("caf")
		s.key(" ")
		s.wantErase("3v1-", true)
		s.wantErase("", true)
		s.wantErase("", true)
		s.wantErase("", false)
	})
}

// 速成滿兩碼就收成字，照舊一次刪一個。
func TestDoubleBackspaceLeavesQuick(t *testing.T) {
	run := func(ms int) (out []proto.Snapshot) {
		eraseWithin(t, ms)
		s := quickSession(t)
		for _, k := range []string{"o", "f", "v", "d", "p", proto.KeyBackspace, proto.KeyBackspace, proto.KeyBackspace, proto.KeyBackspace} {
			snap := s.key(k)
			snap.Revision = 0
			out = append(out, snap)
		}
		return out
	}
	on, off := run(600), run(0)
	for i := range on {
		if on[i].Text() != off[i].Text() || on[i].Handled != off[i].Handled {
			t.Errorf("第 %d 鍵：開啟 %q，關閉 %q", i, on[i].Text(), off[i].Text())
		}
	}
}

// 設定檔的值到引擎，health 回報實際使用的值。
func TestDoubleBackspaceSetting(t *testing.T) {
	for _, c := range []struct{ raw, want string }{
		{"100", "100"}, {"150", "150"}, {"200", "200"}, {"250", "250"}, {"300", "300"}, {"400", "400"}, {"500", "500"}, {"600", "600"},
		{"0", "0"}, {"50", "0"}, {"350", "0"}, {"700", "0"}, {`"300"`, "0"}, {"-300", "0"}, {"null", "0"},
	} {
		root := hostDir(t)
		hostSettings(t, root, []byte(`{"selection":"statistical","double_backspace_ms":`+c.raw+`}`))
		h := runHost(t, nativeHost(t), root, quickPack(t, quickWords()))
		r := exchange(t, h.c, ipc.Envelope{Op: ipc.OpOpen, Kind: "cangjie"})
		if got, on := h.keys(r.Session, "o", "n", "f", proto.KeyBackspace, proto.KeyBackspace).Text(), c.want != "0"; (got == "") != on {
			t.Errorf("%s：連按後組字 %q", c.raw, got)
		}
		info := exchange(t, h.c, ipc.Envelope{Op: ipc.OpHealth}).Info
		if got, reported := info["double_backspace_ms"]; reported != (filepath.Base(os.Getenv("ZC_NATIVE_BIN")) == "native-zigen") || reported && got != c.want { // 只有靈犀字根回報
			t.Errorf("%s：health %q，應為 %q", c.raw, got, c.want)
		}
		h.keys(r.Session, "Escape") // 還在組字時服務會等它打完才結束
		h.op("drain")
		h.wait()
	}
}
