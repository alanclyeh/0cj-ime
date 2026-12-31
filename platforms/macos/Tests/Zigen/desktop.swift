import AppKit
import Carbon

// 真機探針：在登入的桌面裡開兩個文字框，切換輸入模式，把按鍵事件交給系統的 NSTextInputContext（走 IMKit 到輸入法）。
// 不需要輔助使用權限。要先裝好靈犀注音與靈犀字根的完整套件（候選順序照出貨字典），三種輸入法都加入。只在測試帳號執行。
// 用法：desktop <報告.txt> [unavailable | 模式…]。給了模式（Bopomofo、Cangjie、Quick、Array、Dayi）就只各打一個字，移除其中一套後用。
// 模式 Wildcard 測倉頡的 * 查字，Ahead 測打到一半先猜字，DoubleBackspace 測連按兩次 Backspace，GuessCommit 測自動送出猜測的字（都會在測完還原設定），Settings 測設定程式打得開、改了會生效，都只需要靈犀倉頡。結束時換回原來的輸入法。
let codes: [String: (CGKeyCode, CGEventFlags)] = [
    "Space": (49, []), "Enter": (36, []), "Escape": (53, []), "Backspace": (51, []), "KP2": (84, .maskNumericPad),
    "a": (0, []), "d": (2, []), "f": (3, []), "h": (4, []), "i": (34, []), "j": (38, []), "p": (35, []), "q": (12, []),
    "u": (32, []), "v": (9, []), "1": (18, []), "3": (20, []), "7": (26, []), ",": (43, []),
    "b": (11, []), "k": (40, []), "n": (45, []), "2": (19, []), "*": (28, .maskShift), "KP*": (67, .maskNumericPad),
    "c": (8, []), "g": (5, []), "l": (37, []), "m": (46, []), "r": (15, []), "s": (1, []), "t": (17, []), "w": (13, []), "x": (7, []), "y": (16, []),
    "e": (14, []), "o": (31, []), "Left": (123, [.maskNumericPad, .maskSecondaryFn]), "Right": (124, [.maskNumericPad, .maskSecondaryFn]), "Tab": (48, []), "Down": (125, [.maskNumericPad, .maskSecondaryFn]),
]
// 當掉會跳出系統視窗，按「重新打開」又會不帶參數啟動。先檢查完再碰桌面。
guard CommandLine.arguments.count > 1 else { print("用法：desktop <報告.txt> [unavailable | 模式…]"); exit(2) }
let options = Array(CommandLine.arguments.dropFirst(2))
// 給外層腳本用，不開視窗：current 印出目前的輸入法，restore <代號> 換回去（測試當掉時）。
if CommandLine.arguments[1] == "current" {
    print(property(TISCopyCurrentKeyboardInputSource().takeRetainedValue(), kTISPropertyInputSourceID) ?? ""); exit(0)
}
if CommandLine.arguments[1] == "restore", let id = options.first {
    let list = TISCreateInputSourceList([kTISPropertyInputSourceID: id] as CFDictionary, false)?.takeRetainedValue() as? [TISInputSource] ?? []
    exit(list.first.map { TISSelectInputSource($0) } == noErr ? 0 : 1)
}
let codeOf: [Character: String] = [
    "牛": "hq", "肉": "obo", "台": "ir", "北": "lmp", "車": "jwj", "我": "hqi", "想": "dup", "喝": "rapp", "咖": "rksr", "珍": "mgohh", "珠": "mghjd",
    "奶": "vnhs", "對": "tgdi", "不": "mf", "高": "yrbr", "速": "ydl", "公": "ci", "便": "omlk", "利": "hdln", "商": "ycbr", "手": "q", "機": "dvii",
    "沒": "ene", "開": "anmt", "會": "omwa", "時": "agdi", "好": "vnd", "久": "no", "新": "ydhml", "年": "oq", "快": "pdk", "打": "qmn", "電": "mbwu",
    "洗": "ehgu", "衣": "yhv", "筆": "hlq", "記": "yrsu", "型": "mng", "冰": "ime", "淇": "etmc",
]
let sentences = [ // 沒有補全提示的句子；有提示時 Tab 收下補全
    ("牛肉", "j", "麵"), ("牛肉", "d", "麵"), ("台北車", "y", "站"), ("我想喝咖", "r", "啡"), ("珍珠奶", "t", "茶"),
    ("高速公", "r", "路"), ("手機沒", "m", "電"), ("開會時", "a", "間"), ("好久不", "b", "見"),
    ("新年快", "v", "樂"), ("打電", "y", "話"), ("洗衣", "d", "機"), ("筆記型電", "b", "腦"), ("冰淇", "e", "淋"),
]
for key in codeOf.values.joined().map(String.init) + sentences.map({ $0.1 }) where codes[key] == nil { print("按鍵表缺 \(key)"); exit(2) }
for c in sentences.map({ $0.0 }).joined() where codeOf[c] == nil { print("沒有「\(c)」的碼"); exit(2) }
var report = ""

func pump(_ seconds: TimeInterval) {
    let until = Date(timeIntervalSinceNow: seconds)
    while Date() < until {
        if let event = NSApp.nextEvent(matching: .any, until: Date(timeIntervalSinceNow: 0.01), inMode: .default, dequeue: true) { NSApp.sendEvent(event) }
    }
}
func property(_ source: TISInputSource, _ key: CFString) -> String? {
    TISGetInputSourceProperty(source, key).map { Unmanaged<CFString>.fromOpaque($0).takeUnretainedValue() as String }
}
func use(_ id: String) {
    let list = TISCreateInputSourceList([kTISPropertyInputSourceID: id] as CFDictionary, false)?.takeRetainedValue() as? [TISInputSource] ?? []
    let status = list.first.map { TISSelectInputSource($0) } ?? -1
    pump(0.5)
    let now = property(TISCopyCurrentKeyboardInputSource().takeRetainedValue(), kTISPropertyInputSourceID)
    if now != id { finish("FAIL 切換到 \(id)：\(status)，目前是 \(now ?? "-")") }
}
func mode(_ name: String) { use((name == "Bopomofo" ? "com.biggo.inputmethod.0c." : "com.biggo.inputmethod.zigen.") + name) }
let original = TISCopyCurrentKeyboardInputSource().takeRetainedValue()
/// 靈犀字根目前有沒有顯示視窗（候選窗）。
func panelShown() -> Bool {
    let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly], kCGNullWindowID) as? [[String: Any]] ?? []
    let pids = NSRunningApplication.runningApplications(withBundleIdentifier: "com.biggo.inputmethod.zigen").map { Int($0.processIdentifier) }
    return list.contains { pids.contains($0[kCGWindowOwnerPID as String] as? Int ?? -1) && ($0[kCGWindowAlpha as String] as? Double ?? 0) > 0 }
}
func expectPanel(_ step: String, _ shown: Bool) {
    pump(0.3)
    if panelShown() != shown { finish("FAIL \(step)：候選窗\(shown ? "沒有出現" : "還在")") }
    report += "PASS \(step)\n"
}
let updater = FileManager.default.homeDirectoryForCurrentUser.path + "/Library/Input Methods/0c-zigen.app/Contents/MacOS/0c-zigen-update"
/// 執行輸入法選單用的那一支 0c-zigen-update。
func update(_ args: String...) -> String {
    let process = Process(), pipe = Pipe()
    process.executableURL = URL(fileURLWithPath: updater)
    process.arguments = args
    process.standardOutput = pipe
    process.standardError = pipe
    do { try process.run() } catch { finish("FAIL 沒有附更新器：\(error.localizedDescription)") }
    let out = String(decoding: pipe.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self)
    process.waitUntilExit()
    if process.terminationStatus != 0 { finish("FAIL \(args.joined(separator: " "))：\(out)") }
    return out
}
func setting(_ name: String) -> String {
    let status = try? JSONSerialization.jsonObject(with: Data(update("status", "-json").utf8)) as? [String: Any]
    let values = status?["settings"] as? [String: Any]
    if name == "double-backspace", let ms = values?["double_backspace_ms"] as? Int { return ms == 0 ? "off" : String(ms) }
    guard let on = values?[name.replacingOccurrences(of: "-", with: "_")] as? Bool else { finish("FAIL 讀不到設定 \(name)") }
    return on ? "on" : "off"
}
func set(_ name: String, _ value: String) { _ = update("set", name, value, "-apply") }
var restore: [(name: String, value: String)] = [] // 測試改過、還沒還原的設定
func putBack() {
    while let (name, value) = restore.popLast() { // 先拿掉再還原：還原失敗會呼叫 finish，不能再繞回同一項
        set(name, value)
        if setting(name) != value { finish("FAIL 設定 \(name) 沒有還原") }
        report += "PASS 設定還原\n"
    }
}
func settings() {
    let id = "com.biggo.zigen.settings"
    func windowShown() -> Bool {
        let pids = NSRunningApplication.runningApplications(withBundleIdentifier: id).map { Int($0.processIdentifier) }
        let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly], kCGNullWindowID) as? [[String: Any]] ?? []
        return list.contains { pids.contains($0[kCGWindowOwnerPID as String] as? Int ?? -1) && $0[kCGWindowLayer as String] as? Int == 0 }
    }
    if !NSRunningApplication.runningApplications(withBundleIdentifier: id).isEmpty { finish("FAIL 請先關閉設定程式再測") }
    _ = update("open-settings") // 選單的「設定…」執行的命令
    for _ in 0..<40 where !windowShown() { pump(0.25) }
    if !windowShown() { finish("FAIL 設定視窗沒有出現") }
    report += "PASS 設定視窗打得開\n"
    pump(1)
    NSRunningApplication.runningApplications(withBundleIdentifier: id).forEach { $0.terminate() }
    app.activate(ignoringOtherApps: true); pump(1)
    // 引擎沒填版本號時，設定程式會誤報「新版已安裝，請登出」。
    let state = try? JSONSerialization.jsonObject(with: Data(update("status", "-json").utf8)) as? [String: Any]
    let engine = (state?["runtime"] as? [String: Any])?["version"] as? String, installed = state?["installed"] as? String
    if engine == nil || engine != installed { finish("FAIL 引擎版本 \(engine ?? "-")，安裝版本 \(installed ?? "-")") }
    report += "PASS 引擎版本與安裝版本相同\n"
    restore = [("output-simplified", setting("output-simplified"))]
    mode("Cangjie")
    for on in [true, false] {
        set("output-simplified", on ? "on" : "off")
        pump(1); other.focus(); box.focus()
        box.press("a", "n", "Space"); box.expect("輸出簡體字\(on ? "開啟" : "關閉")後生效", on ? "门" : "門"); box.clear()
    }
    putBack()
}
func ahead() {
    mode("Cangjie")
    restore = [("guess-ahead", setting("guess-ahead"))]
    // dep（木水心）在出貨字典沒有對應的字，de 有「权」。
    // 打出「牛肉」，後面接著打的碼有前文。
    func beef() { box.clear(); other.focus(); box.focus(); box.press("h", "q", "Space", "o", "b", "o", "Space") }
    set("guess-ahead", "off"); pump(1)
    beef(); box.press("d", "Tab"); box.expect("關閉時 Tab 不動", "牛肉木", marked: "木")
    box.press("e", "p"); expectPanel("關閉時沒有字的碼不列候選", false); box.press("Escape")
    set("guess-ahead", "on"); pump(1)
    beef(); box.press("d"); expectPanel("開啟後列出候選", true)
    box.press("Tab"); box.expect("Tab 收下第一個猜字", "牛肉麵"); expectPanel("收下後不提示字根", false)
    beef(); box.press("d", "2"); box.expect("數字選猜字", "牛肉麵")
    beef(); box.press("d", "Space"); box.expect("空白仍送對應的字", "牛肉木")
    beef(); box.press("d", ","); box.expect("標點仍先送對應的字", "牛肉木，")
    beef(); box.press("d", "e", "p"); box.expect("只有猜字時留著組字", "牛肉木水心", marked: "木水心"); expectPanel("只有猜字也列出", true)
    box.press(","); box.expect("只有猜字時標點不送字", "牛肉木水心", marked: "木水心")
    box.press("Space"); box.expect("只有猜字時空白不送字", "牛肉木水心", marked: "木水心"); expectPanel("空白列出猜錯碼的字", true)
    box.press("Backspace", "p", "Tab"); box.expect("退格重打後 Tab 收下猜字", "牛肉麴")
    beef(); box.press("d", "e", "p", "Down", "Space"); box.expect("方向鍵移到猜字後空白送出", "牛肉麴")
    beef(); box.press("d", "e", "p", "Enter"); box.expect("只有猜字時 Enter 送出字母", "牛肉dep")
    beef(); box.press("d", "e", "p", "Escape"); box.expect("Esc 清掉", "牛肉")
    beef(); box.press("v", "*", "d", "Tab"); box.expect("含 * 的碼 Tab 不動", "牛肉女*木", marked: "女*木"); box.press("Escape"); box.clear()
    for field in [box, blind] { context(field); field.clear() }
    putBack()
}
/// 讀得到（box）與讀不到（blind）游標前文字的文字框，結果要相同。
func context(_ field: Box) {
    let name = field === blind ? "讀不到前文" : "讀得到前文"
    func type(_ text: String) { for c in text { for k in codeOf[c]! { field.press(String(k)) }; field.press("Space") } }
    func fresh(_ text: String) { field.clear(); other.focus(); field.focus(); type(text) }
    for (left, code, want) in sentences {
        fresh(left); field.press(code, "Tab"); field.expect("\(name)：\(left)＋\(code)", left + want)
    }
    for cancel in ["Escape", "Backspace"] {
        fresh("牛肉")
        for i in 1...3 { field.press("j", cancel); field.expect("\(name)：\(cancel) 取消第 \(i) 次", "牛肉") }
        field.press("j", "Tab"); field.expect("\(name)：\(cancel) 取消後再打", "牛肉麵")
        for i in 1...3 { field.press("Backspace", "j", "Tab"); field.expect("\(name)：刪掉麵再打第 \(i) 次", "牛肉麵") }
        field.press("Backspace", "j", "Space", "Backspace", "j", "Tab"); field.expect("\(name)：送出十、刪掉再打", "牛肉麵")
    }
    fresh("牛肉"); field.press("m", ","); type("台北車"); field.press("y", "Tab"); field.expect("\(name)：標點後換一句", "牛肉一，台北車站")
    fresh("牛肉"); field.press("Escape", "j", "Tab"); field.expect("\(name)：多按 Esc", "牛肉麵")
    guard field === box else { return }
    fresh("牛肉"); field.press("Left", "Right", "j", "Tab"); field.expect("\(name)：移開游標再回來", "牛肉麵")
    fresh("牛肉"); other.focus(); field.focus(); field.press("j", "Tab"); field.expect("\(name)：離開輸入框再回來", "牛肉麵")
}
func doubleBackspace() {
    mode("Cangjie")
    restore = [("double-backspace", setting("double-backspace"))]
    let five = ["y", "r", "h", "h", "i"]
    /// 前面先有一個已經送出的「牛」，再打五碼。先按 Esc：上一項沒打完的碼在換輸入框時會送出字母。
    func start(_ field: Box) { field.focus(); field.press("Escape"); field.clear(); other.focus(); field.focus(); field.press("h", "q", "Space"); field.press(five) }
    set("double-backspace", "200"); pump(1)
    for field in [box, blind] {
        let name = field === blind ? "讀不到前文" : "讀得到前文"
        start(field); field.press("Backspace"); field.expect("\(name)：按一下刪一碼", "牛卜口竹竹", marked: "卜口竹竹")
        start(field); field.press("Backspace", "Backspace"); field.expect("\(name)：連按兩下清掉", "牛")
        start(field); field.press(five.map { _ in "Backspace" }); field.expect("\(name)：五碼連按五下不刪前文", "牛")
        start(field); field.press((five + ["i"]).map { _ in "Backspace" }); field.expect("\(name)：第六下才刪前文", "")
        start(field)
        for left in ["卜口竹竹", "卜口竹", "卜口"] { field.press("Backspace"); pump(0.4); field.expect("\(name)：慢按剩\(left)", "牛" + left, marked: left) }
        start(field); field.press("Backspace", "Backspace"); pump(0.5); field.press("Backspace"); field.expect("\(name)：清掉後停一下再按，刪前文", "")
        start(field); field.press("Backspace", "Backspace"); field.press("h", "q", "i", "Space"); field.expect("\(name)：清掉後接著打字", "牛我")
    }
    set("double-backspace", "off"); pump(1)
    start(box); box.press("Backspace", "Backspace"); box.expect("關閉時一次刪一碼", "牛卜口竹", marked: "卜口竹"); box.press("Escape"); box.clear()
    putBack()
}
func guessCommit() {
    mode("Cangjie")
    restore = [("guess-auto-commit", setting("guess-auto-commit")), ("double-backspace", setting("double-backspace"))]
    // 「聽」是 sgjwp。
    func start(_ field: Box, _ keys: String...) { field.focus(); field.press("Escape"); field.clear(); other.focus(); field.focus(); field.press(keys) }
    set("guess-auto-commit", "on"); set("double-backspace", "200"); pump(1)
    for field in [box, blind] {
        let name = field === blind ? "讀不到前文" : "讀得到前文"
        start(field, "s", "g", "j", "w", "Space", "p"); field.expect("\(name)：按過空白再打字根", "聽心", marked: "心")
        field.press("Backspace", "Backspace"); field.expect("\(name)：連按兩下不刪剛送出的字", "聽")
        pump(0.5); field.press("Backspace"); field.expect("\(name)：停一下再按才刪", "")
        start(field, "s", "g", "j", "w", "o", "h", "q", "i", "Space"); field.expect("\(name)：打滿後接著打下一個字", "聽我")
    }
    set("guess-auto-commit", "off"); pump(1)
    start(box, "s", "g", "j", "w", "Space", "p", "Space"); box.expect("關閉時接在後面", "聽"); box.clear()
    putBack()
}
func wildcard() {
    mode("Cangjie")
    box.press("*"); box.expect("還沒打字根時 * 是星號", "*"); box.clear()
    // 換一次輸入框，前文從頭算。
    other.focus(); box.focus()
    box.press("v")
    box.press("*"); box.expect("v* 組字", "女*", marked: "女*"); expectPanel("打 * 就列出候選窗", true)
    box.press("d"); box.expect("v*d 組字", "女*木", marked: "女*木"); expectPanel("再打字根候選窗還在", true)
    box.press("*", "KP*"); box.expect("第二個 * 沒有反應", "女*木", marked: "女*木")
    box.press("Space"); box.expect("空白送出第一個字", "好"); expectPanel("送出後提示字根碼", true)
    pump(3); expectPanel("提示自己收起", false); box.clear()
    other.focus(); box.focus()
    box.press("v", "n", "d", "Space"); box.expect("沒用 * 照常送字", "好"); expectPanel("沒用 * 不提示", false); box.clear()
    other.focus(); box.focus()
    box.press("v", "*", "d", "2"); box.expect("數字選第二個字", "她"); box.clear()
    other.focus(); box.focus()
    box.press("v", "n", "*", "Backspace", "d", "Space"); box.expect("退格刪掉 * 後照常打字", "好"); box.clear()
    box.press("v", "*", "Escape"); box.expect("Esc 清掉", "")
    other.focus(); box.focus()
    box.press("k", "*", "Space"); box.expect("沒有前文依字頻", "有"); box.clear()
    other.focus(); box.focus()
    box.press("b", "b", "Space"); box.expect("打出朋", "朋")
    box.press("k", "*", "Space"); box.expect("依前文排序", "朋友"); box.clear()
}
func finish(_ line: String) -> Never {
    report += line + "\n"
    putBack()
    TISSelectInputSource(original)
    try? report.write(toFile: CommandLine.arguments[1], atomically: true, encoding: .utf8)
    exit(line.hasPrefix("FAIL") ? 1 : 0)
}

/// 不讓輸入法讀文字的 App。
final class Blind: NSTextView {
    override func attributedSubstring(forProposedRange range: NSRange, actualRange: NSRangePointer?) -> NSAttributedString? { nil }
}
final class Box {
    let view: NSTextView
    init(_ frame: NSRect, _ window: NSWindow, blind: Bool = false) {
        view = blind ? Blind(frame: frame) : NSTextView(frame: frame)
        view.font = .systemFont(ofSize: 28)
        view.isAutomaticSpellingCorrectionEnabled = false
        view.isAutomaticTextCompletionEnabled = false
        window.contentView!.addSubview(view)
    }
    func focus() { view.window!.makeFirstResponder(view); pump(0.3) }
    func press(_ names: String...) { press(names) }
    func press(_ names: [String]) {
        for name in names {
            if !app.isActive { finish("FAIL 焦點跑掉，停止測試") }
            if name == "Shift" {
                for flags: CGEventFlags in [.maskShift, []] {
                    let event = CGEvent(keyboardEventSource: nil, virtualKey: 60, keyDown: flags == .maskShift)!
                    event.type = .flagsChanged; event.flags = flags
                    event.timestamp = CGEventTimestamp(ProcessInfo.processInfo.systemUptime * 1_000_000_000)
                    _ = view.inputContext!.handleEvent(NSEvent(cgEvent: event)!)
                }
                pump(0.7)
                continue
            }
            guard let (code, flags) = codes[name] else { finish("FAIL 按鍵表缺 \(name)") }
            let event = CGEvent(keyboardEventSource: nil, virtualKey: code, keyDown: true)!
            event.flags = flags
            event.timestamp = CGEventTimestamp(ProcessInfo.processInfo.systemUptime * 1_000_000_000)
            view.keyDown(with: NSEvent(cgEvent: event)!)
            pump(0.08)
        }
        pump(0.1)
    }
    /// text：文字框的全部內容；marked：其中組字的部分。
    func expect(_ step: String, _ text: String, marked: String = "") {
        let range = view.markedRange()
        let got = range.length > 0 && range.location != NSNotFound ? (view.string as NSString).substring(with: range) : ""
        if view.string != text || got != marked { finish("FAIL \(step)：\(view.string)（組字 \(got)），應為 \(text)（\(marked)）") }
        report += "PASS \(step)\n"
    }
    func clear() { view.string = "" }
}

let app = NSApplication.shared
app.setActivationPolicy(.regular)
let window = NSWindow(contentRect: NSRect(x: 300, y: 350, width: 640, height: 320), styleMask: [.titled], backing: .buffered, defer: false)
window.title = "0c zigen"
let box = Box(NSRect(x: 10, y: 170, width: 620, height: 140), window), other = Box(NSRect(x: 10, y: 10, width: 305, height: 140), window)
let blind = Box(NSRect(x: 325, y: 10, width: 305, height: 140), window, blind: true)
app.finishLaunching()
window.makeKeyAndOrderFront(nil)
app.activate(ignoringOtherApps: true)
pump(1)
box.focus()

if options == ["unavailable"] {
    for name in ["Cangjie", "Quick"] {
        mode(name)
        box.press("h", "q", "i", "7", "Space"); box.expect("\(name) 開不了時按鍵原樣交給 App", "hqi7 ")
        box.clear()
    }
    mode("Bopomofo"); box.press("j"); box.expect("注音照常", "ㄨ", marked: "ㄨ")
    box.press("Escape"); box.expect("注音 Esc", "")
    finish("全部通過")
}
if !options.isEmpty {
    for name in options {
        if name == "Wildcard" { wildcard(); continue }
        if name == "Ahead" { ahead(); continue }
        if name == "DoubleBackspace" { doubleBackspace(); continue }
        if name == "GuessCommit" { guessCommit(); continue }
        if name == "Settings" { settings(); continue }
        mode(name)
        switch name {
        case "Cangjie": box.press("h", "q", "i", "Space")
        case "Quick": box.press("d", "p", "Enter")
        case "Array": box.press("a", "a", "Space")
        case "Dayi": box.press("d", "j", "Space")
        default: box.press("j", "i", "3", "Enter")
        }
        box.expect("\(name) 打得出字", ["Quick": "想", "Array": "二", "Dayi": "明"][name] ?? "我"); box.clear()
    }
    finish("全部通過")
}
mode("Cangjie")
box.press("h", "q", "i"); box.expect("打碼顯示字根", "竹手戈", marked: "竹手戈")
pump(3) // 留時間截候選窗
box.press("Space"); box.expect("空白送出第一個字", "我"); box.clear()
box.press("h", "q", "i", "KP2"); box.expect("數字鍵盤選第二個", "牫"); box.clear()
box.press("d", "v", "p", "Space"); box.expect("空白列出猜測，不送出", "木女心", marked: "木女心")
box.press("1"); box.expect("數字選猜測", "民"); box.clear()
box.press("d", "u", "Backspace"); box.expect("退格刪一碼", "木", marked: "木")
box.press("u", "p", "Enter"); box.expect("Enter 送出字", "想"); box.clear()
box.press("q", "q", "q", "q", "q", "q"); box.expect("最多五碼", "手手手手手", marked: "手手手手手")
box.press("Escape"); box.expect("Esc 清掉碼", "")
box.press("h", "q", "i", ","); box.expect("標點先送字", "我，"); box.clear()
box.press("7", "Space", "7", "Backspace"); box.expect("沒有組字時交還按鍵", "7 "); box.clear()
mode("Quick")
box.press("d", "p"); box.expect("速成滿兩碼收字", "想", marked: "想")
box.press("Enter"); box.expect("速成 Enter 送出", "想"); box.clear()
box.press("h", "i", "a", "f"); box.expect("整句依詞選字", "風景", marked: "風景")
pump(2)
box.press("Enter"); box.expect("送出整句", "風景"); box.clear()
mode("Cangjie"); box.press("h", "q", "i")
mode("Quick"); box.expect("倉頡換速成時送字", "我")
box.press("d", "p"); box.expect("換成速成", "我想", marked: "想")
mode("Bopomofo"); box.expect("速成換注音時送字", "我想")
box.press("j"); box.expect("換成注音", "我想ㄨ", marked: "ㄨ")
box.press("Escape"); box.expect("注音 Esc", "我想")
mode("Cangjie"); box.press("h", "q", "i")
use("com.apple.keylayout.ABC"); box.expect("倉頡換英文鍵盤時送字", "我想我")
mode("Quick"); box.press("d", "p", "Enter"); box.expect("從英文鍵盤換成速成", "我想我想"); box.clear()
mode("Cangjie"); box.press("h", "q", "i")
other.focus(); box.expect("換輸入框時送字", "我")
other.press("d", "u", "p", "Space"); other.expect("另一個輸入框", "想")
box.focus(); box.press("a"); box.expect("回到第一個輸入框", "我日", marked: "日")
box.press("Escape"); box.expect("回到第一個輸入框 Esc", "我")
finish("全部通過")
