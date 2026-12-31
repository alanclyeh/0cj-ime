import Foundation

/// 游標前的文字：已確認前文（InputController.confirmDocumentContext）與「游標前一個字是阿拉伯數字」（#337）共用同一套讀法。
/// 只讀游標（無選取）前面幾個 UTF-16 單位拿來判斷，讀到的文字不記錄，除了 LeftText 也不送給引擎。讀取由呼叫端給
/// （IMKTextInput 的 attributedSubstring(from:)），這裡只有邏輯，方便測試。
enum CaretText {
    /// 游標前 length 個 UTF-16 單位。App 回報不出游標（NSNotFound）、有選取範圍、游標前不足 length 個、
    /// 讀不到或讀回的長度不對時 nil。
    static func before(selection: NSRange, length: Int, read: (NSRange) -> String?) -> String? {
        guard length > 0, selection.location != NSNotFound, selection.length == 0, selection.location >= length,
              let text = read(NSRange(location: selection.location - length, length: length)),
              (text as NSString).length == length else { return nil }
        return text
    }

    /// 游標前一個字是不是阿拉伯數字（#337）。文件開頭是 false；App 回報不出游標、有選取範圍或讀不到時 nil
    /// （不送，引擎照它自己記的）。同 Windows 外殼的 context::digit_before。
    static func digitBefore(selection: NSRange, read: (NSRange) -> String?) -> Bool? {
        guard selection.location != NSNotFound, selection.length == 0 else { return nil }
        if selection.location == 0 { return false }
        guard let unit = before(selection: selection, length: 1, read: read)?.utf16.first else { return nil }
        return isDigit(unit)
    }

    /// 半形 0–9 或全形 ０–９。
    static func isDigit(_ unit: UInt16) -> Bool { (0x30...0x39).contains(unit) || (0xFF10...0xFF19).contains(unit) }
}

/// 倉頡打到一半先猜字的前文：同一句裡游標前的漢字，交給本機的引擎，只留在記憶體。
/// 每次開始組字都重新算，取消後再打同一個碼，結果才會相同。讀得到就用讀到的；App 不給讀，
/// 或剛送出、剛刪掉的字還沒跟上時，用自己記的。
struct LeftText {
    static let limit = 16
    /// App 更新游標前文字的時限（秒），之後還不一樣就是文字真的變了。
    static let settle: TimeInterval = 0.5
    /// 確定緊接在游標前的文字：讀到的，加上之後自己送出、退格刪掉的；不確定時 nil。
    private var own: String?
    private var knownAt: TimeInterval = 0 // 上一次確定 own 的時間，之後點過滑鼠就不算
    private var changedAt: TimeInterval = 0 // 上一次送出或刪字的時間
    private var beforeDelete = "" // 這一串退格之前的 own
    private var readable = false // 這個 App 曾讀到過文字
    private var base = ""

    /// 游標前最多 limit 個 UTF-16 單位；開頭是空字串，App 回報不出來或有選取範圍時 nil。
    static func read(selection: NSRange, read: (NSRange) -> String?) -> String? {
        guard selection.location != 0 || selection.length != 0 else { return "" }
        return CaretText.before(selection: selection, length: min(limit, selection.location), read: read)
    }

    /// 開始組字：回傳要交給引擎的前文。clicked 是距離上一次按下滑鼠的秒數。
    mutating func start(seen: String?, clicked: TimeInterval, now: TimeInterval) -> String {
        dropIfClicked(clicked, now: now)
        if seen?.isEmpty == false { readable = true }
        if let own, !trusts(seen, over: own, settled: now - changedAt >= Self.settle) {
            base = own
        } else {
            base = seen ?? ""
            own = seen
            knownAt = now
        }
        let han = base.unicodeScalars.reversed().prefix { $0.properties.isIdeographic }
        return String(String.UnicodeScalarView(han.reversed()))
    }
    private func trusts(_ seen: String?, over own: String, settled: Bool) -> Bool {
        guard let seen else { return false }
        // 從沒讀到過字的 App 可能一律說游標在開頭。
        if settled { return readable }
        guard seen.hasSuffix(own) else { return false }
        // 讀到的還停在退格刪到一半的樣子。
        return !beforeDelete.indices.dropFirst(own.count).contains { seen.hasSuffix(beforeDelete[...$0]) }
    }
    private mutating func dropIfClicked(_ clicked: TimeInterval, now: TimeInterval) {
        if clicked <= now - knownAt { own = nil }
    }
    mutating func committed(_ text: String, now: TimeInterval) {
        base = String((base + text).suffix(Self.limit))
        own = base
        beforeDelete = ""
        changedAt = now
        knownAt = now
    }
    /// 沒在組字時交還 App 的按鍵：退格刪掉游標前一個字，Esc 不動文字，其他的不確定。
    /// App 這時還沒處理這個鍵，沒記到前文的話先讀 seen，才知道退格刪掉的是哪個字。
    mutating func passed(_ key: String?, seen: @autoclosure () -> String?, clicked: TimeInterval, now: TimeInterval) {
        if key == "Escape" { return }
        dropIfClicked(clicked, now: now)
        guard key == "Backspace", let own = own ?? seen(), !own.isEmpty else { forget(); return }
        if beforeDelete.isEmpty || now - changedAt >= Self.settle { beforeDelete = own }
        self.own = String(own.dropLast())
        changedAt = now
        knownAt = now
    }
    mutating func forget() { own = nil }
}
