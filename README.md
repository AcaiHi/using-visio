# using-visio：把 SVG 和 Visio 圖變成無白邊、雙擊可編輯的 Office 嵌入檔

[![CI](https://github.com/AcaiHi/using-visio/actions/workflows/ci.yml/badge.svg)](https://github.com/AcaiHi/using-visio/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/AcaiHi/using-visio)](https://github.com/AcaiHi/using-visio/releases)
[![Go](https://img.shields.io/badge/Go-1.24-00ADD8?logo=go&logoColor=white)](src/go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

**繁體中文** | [English](README.en.md)

寫論文、簡報或技術文件時，很多人習慣把圖做成 Visio 物件插進 Word 或 PowerPoint——這樣事後改一個字只要雙擊就能打開 Visio 修改，不用重畫再重截圖。但如果你直接用 Office 的「插入 → 物件 → 由檔案建立」把 `.vsd` / `.vsdx` 塞進去，或是拿 AI / 向量工具產出的 `.svg` 匯入 Visio，幾乎一定會撞上四個煩人狀況：

- **白邊大到離譜**：背景頁的外框、沒裁掉的多餘頁面、過寬的純文字框，都會把嵌入範圍撐得比圖形本身大一圈。
- **顯示錯頁**：多頁 Visio 檔插進 Word 後，顯示的是「存檔時停留的那一頁」，不是你要的那一頁。
- **SVG 一匯入就爆取消或暴漲**：合法的 SVG 2 `<marker orient="auto-start-reverse">` 會直接讓 Visio 噴出 `COMError: 取消`；根節點寫 `width="100%" height="100%"` 會讓匯入後的頁面暴增成幾十吋。
- **離線網路印表機害 Visio 閃退**：Windows 預設印表機如果掛在公司或實驗室的離線網路印表機（`WSD-*` / `IP_*`），Visio 一跑自動化就卡死或閃退，還完全沒提示。

這個專案同時是一個**原生 Go 單一執行檔 CLI（`visio-cli`）**與 **Agent Skill**。它不靠 Python、不靠 `comtypes`，在 Windows 直接透過原生 Go COM（`go-ole`）幫你把 `.svg`、`.vsd` 或 `.vsdx` 的指定前景頁整理成**零白邊、單前景頁、文字可編輯、雙擊直接回 Visio 修改**的 `.vsd`；而且內建的 `visioSafeSVG` 淨化器是 100% 純 Go，在 Linux / macOS / CI 上也能離線獨立執行。

**目錄**：[它能幫你做什麼](#它能幫你做什麼) · [它怎麼運作](#它怎麼運作) · [實戰驗證與效能數據](#實戰驗證與效能數據) · [進階：自己跑 CLI](#進階自己跑-cli) · [常見問題](#常見問題) · [檔案結構](#檔案結構) · [安裝](#安裝) · [版本演進](CHANGELOG.md)

---

## 它能幫你做什麼

| 你想做的事 | 直接這樣跟 Agent 說 |
| :--- | :--- |
| 把 SVG 轉成可雙擊編輯的無邊界 VSD | 「幫我把這張 `architecture.svg` 轉成無邊界 `.vsd`，等下要插進 Word」 |
| 從多頁 Visio 抽出一頁且不要白邊 | 「這份 `multi-page.vsd` 有三個前景頁跟背景頁，幫我把第二個前景頁做成無邊界 `.vsd`」 |
| 去掉超大背景框、不改動原檔 | 「`flow.vsdx` 的背景頁外框太大，不要背景頁內容，幫我另外存一份無邊界 `.vsd`」 |
| 先檢查這台電腦能不能順跑 Visio COM | 「幫我檢查一下 Visio 環境，看預設印表機有沒有風險」 |
| 唯讀查看一份 Visio 檔裡面有哪些頁和文字 | 「幫我看一下 `diagram.vsd` 裡面有幾頁、各頁套了哪個背景頁、有哪些文字」 |
| 在 Linux / macOS / CI 先修好 Visio 不相容的 SVG | 「幫我把這批 SVG 跑一次 `sanitize-svg`，把 `auto-start-reverse` 和百分比寬高清乾淨」 |

這個工具刻意維持單一職責：**只負責淨化、轉換與唯讀驗證 Visio 檔**。它不會擅自改你的原檔、不會動你的系統預設印表機，也不負責幫你決定要把圖插進 Word / PowerPoint 的哪個段落。

---

## 它怎麼運作

![using-visio 無邊界 Visio 轉換工作流程](docs/diagrams/architecture-zh.png)

> 本架構流程圖由原生 Go 繪圖工具 `actflow v1.1.0` 自宣告式 YAML 編譯產生（[查看純向量 SVG](docs/diagrams/architecture-zh.svg) · [YAML 流程定義](docs/diagrams/architecture-zh.yaml)）。

### 四道關鍵防線

1. **純 Go `visioSafeSVG` 預處理（跨平台可用）**：
   - `convert` 預設將基礎三角形 `<marker>`（`line`/`polyline`/`polygon`/`path`，支援 `markerUnits`、`viewBox` 與 `context-stroke`）展開為顯式 `<polygon>` 箭頭（亦可使用 `--keep-markers` 停用，或於 `sanitize-svg --expand-markers` 離線單獨執行），根治 Visio 匯入時誤套 `BeginArrow` 或反轉箭頭方向的問題。
   - 把剩餘 `<marker orient="auto-start-reverse">` 改寫成 `orient="auto"`，並複製旋轉 180 度的 `<id>__rev` 給 `marker-start`（支援 XML 屬性與 CSS `style`）。
   - 把根節點百分比 `width`/`height` 依 `viewBox` 換成明確 `px` 尺寸，避免頁面暴漲；偵測 `<foreignObject>` 並提前警告。
2. **兩階段安全刪頁（只留目標前景頁）**：
   - `--page` 嚴格只計前景頁，自動略過穿插其中的背景頁。
   - 先遍歷全檔解除所有頁面的 `BackPage` 關聯，再「先刪其餘前景頁、最後才刪背景頁」，根治多頁檔案中 Visio 因殘餘參照拒絕刪除背景頁的隱藏坑。
3. **中英字型鎖定、文字框緊縮與 `PinX` 校準 + 零頁邊**：
   - 支援 `--font-latin` 與 `--font-asian`（SVG 來源亦可依 `font-family` 自動偵測 CJK 字型），在文字框量測前遞迴鎖定 `visSectionCharacter` 全列 `Char.Font` 與 `Char.AsianFont`（Col 51，並內建英文與繁簡中本地化字型別名對映），防止中文字退回新細明體（`PMingLiU`）。
   - 選配 `--calibrate-text` 透過暫存雙角極微定錨框與單調文字比對，依原 SVG `text-anchor` 校準 `LocPinX`、`Para.HorzAlign` 與 `PinX`（校準完立即刪除暫存定錨框）。
   - 以唯一隨機名稱暫時 User 列（`tw_tmp_<8hex>`）量測 `TEXTWIDTH(TheText) * 1.03` 並於寫入 `Width` 後重讀 `LocPinX`，相容 `Width*0.5` / `Width` 公式錨點；四邊頁邊歸零並呼叫 `ResizeToFitContents()`，輸出標準 OLE `.vsd`（`D0 CF 11 E0`）。
4. **Win32 預檢與零殘留收尾**：
   - `doctor` 透過原生 `winspool.drv`（`GetDefaultPrinterW` + `GetPrinterW` Level 2）在毫秒內抓出 `WSD-*`、`IP_*`、UNC 或離線預設印表機，並以 `GetUserObjectInformationW` 偵測是否處於非互動隔離桌面。
   - COM 呼叫鎖定 STA OS 執行緒，結束時設 `doc.Saved = true` 關閉檔案並透過 Win32 Toolhelp32 PID 差分**只清理本次新啟動且殘留的 `VISIO.EXE`**，絕不誤殺你原本開著的 Visio 視窗。

---

## 實戰驗證與效能數據

以下數據全數取自真實 Microsoft Visio 16.0（Windows 11）與自動化 CI（`go test -race -cover`）實測：

### 1. 真實 Visio 16.0 對照實測（`examples/` 公開測資）

| 測資與場景 | 舊行為 / 關閉防護 | `visio-cli`（v1.0.0）實測結果 |
| :--- | :--- | :--- |
| `examples/bidirectional-arrows.svg`（`auto-start-reverse` + `100%` 寬高） | `--keep-raw-svg` 立刻觸發 Visio COM 例外 `取消。`（exit 1） | 自動改寫 `1` 組 marker 與百分比尺寸，成功輸出 `3.99 x 0.66 in` OLE `.vsd`（`D0 CF 11 E0`），中文字完整可編輯，`0` 殘留進程 |
| `examples/multi-page-architecture.vsd --page 2`（3 前景頁 + 共用背景頁 `FrameBG`） | 單純逆序刪頁會殘留 `Page 2 "FrameBG"` | 兩階段刪頁後僅剩 1 頁 `"Core Pipeline"`（`4.41 x 1.01 in`、`back_page=none`），`0` 殘留進程 |
| `examples/oversized-bg-flow.vsdx`（小流程圖 + `16x11 in` 大外框背景頁） | 插入 Office 被背景頁撐大至 `16x11 in` | 解除背景頁並緊縮至 `3.81 x 0.81 in`，原檔未動 |
| `visio-cli doctor --quick`（實機含 `HP LaserJet M607` WSD 佇列） | 舊版只查名稱前綴，無法辨識本機 WSD 網路連接埠 | 純 Win32 API 毫秒級精準發出 `[WARN] Default Printer: ... (network port WSD-...)` 並提示切換 `Microsoft Print to PDF` |

### 2. 純 Go `visioSafeSVG` 微基準測試與測試覆蓋率

測試環境：Windows 11 / Go 1.24 / Intel Core i7-14700F（`go test -run=^$ -bench=. -benchmem -count=3 ./internal/svgsafe`）：

| Benchmark 項目 | 延遲（ns/op） | 吞吐量（MB/s） | 記憶體配置 |
| :--- | ---: | ---: | ---: |
| `BenchmarkSanitizeSmallSVG`（單 marker + 百分比尺寸） | ~12,600 ns/op | **~23.3 MB/s** | 15 KB / 102 allocs |
| `BenchmarkSanitizeComplexDiagram`（200 節點 + 雙 marker，~49 KB） | ~462,000 ns/op | **~106.7 MB/s** | 746 KB / 422 allocs |
| `BenchmarkSanitizeCleanSVG`（已乾淨大型圖快速路徑） | ~62,900 ns/op | **~804.4 MB/s** | 116 KB / 3 allocs |

離線單元測試覆蓋率（Ubuntu CI `go test -race -cover`）：`main` **89.9%**、`internal/doctor` **100.0%**、`internal/svgsafe` **95.6%**、`internal/visio` **98.4%**。Windows 與 Ubuntu 雙平台皆通過 `-race` 與 `checkptr` 檢查。

---

## 進階：自己跑 CLI

所有子命令的旗標都可以放在檔案路徑前面或後面，也全數支援 `--json`：

```powershell
# 1. 環境與印表機風險檢查（--quick 只查登錄檔與印表機，不啟動 Visio）
visio-cli doctor
visio-cli doctor --quick --json

# 2. 離線 SVG 淨化（Linux / macOS / Windows 皆可用）
visio-cli sanitize-svg examples/bidirectional-arrows.svg -o safe.svg
visio-cli sanitize-svg examples/cjk-mixed-arrows.svg --expand-markers -o expanded.svg
visio-cli sanitize-svg examples/bidirectional-arrows.svg --check   # 需改寫回傳 exit 3
visio-cli sanitize-svg diagram.svg --in-place

# 3. 轉成無邊界 .vsd（Windows + Microsoft Visio）
visio-cli convert examples/bidirectional-arrows.svg
visio-cli convert examples/cjk-mixed-arrows.svg --font-latin "Times New Roman" --font-asian "Microsoft JhengHei" --calibrate-text
visio-cli convert examples/multi-page-architecture.vsd out.vsd --page 2
visio-cli convert examples/oversized-bg-flow.vsdx --json           # 預設輸出 *-tight.vsd

# 4. 唯讀檢視 Visio 檔頁面與文字
visio-cli info out.vsd --all
visio-cli info out.vsd --all --json

# 5. 查看版本
visio-cli --version
```

---

## 常見問題

**Q：為什麼要從 Python 改寫成 Go？**
原本的 Python 腳本需要安裝 Python 3.8+ 與 `comtypes`，在 WSL、Git Bash、PowerShell 混用時常踩編碼與直譯器路徑坑，而且沒辦法在 Linux / macOS CI 上獨立執行 SVG 預處理。改用 Go 後，Windows 端只需一個 ~2.85 MB 的 `visio-cli.exe` 直連 Visio COM（零 Python 依賴），非 Windows 平台也能直接跑 `sanitize-svg` 與 `doctor`；詳細取捨見 [CHANGELOG.md](CHANGELOG.md)。

**Q：沒有安裝 Microsoft Visio 的 Linux 或 macOS 能用嗎？**
`visio-cli convert` 與 `visio-cli info` 依賴 Windows 的 Microsoft Visio COM 引擎，只能在裝有 Visio 的 Windows 上執行；但 `visio-cli sanitize-svg` 是 100% 純 Go，在 Linux / macOS / CI 上都能直接用來檢查與修補 SVG，再交給 Windows 轉檔。

**Q：這個工具會修改我的原始檔案或系統印表機設定嗎？**
都不會。`convert` 永遠操作副本且禁止輸出路徑覆蓋輸入檔，`info` 以 `visOpenCopy + visOpenRO` 唯讀副本開啟；`doctor` 偵測到離線或網路印表機時只會印出警告，絕不會擅自改動你的系統預設印表機。

**Q：轉換出來的 `.vsd` 怎麼插進 Word 或 PowerPoint？**
在 Word 或 PowerPoint 選「插入 → 物件 → 由檔案建立」，挑選產出的 `.vsd` 檔案即可（不要勾「顯示為圖示」）。嵌入後的邊界會剛好貼齊圖形，雙擊就能直接開啟 Visio 修改文字與線條。

---

## 檔案結構

```text
using-visio/
├── README.md                  繁體中文使用與設計說明
├── README.en.md               English documentation
├── CHANGELOG.md               從 v0.1.0（Python COM）到 v1.0.0（Go visio-cli）的完整演進
├── LICENSE                    MIT License
├── SKILL.md                   給 Agent 載入的核心工作流與命令規格
├── .github/workflows/         Ubuntu + Windows CI（go test -race -cover + 4 平台編譯）與 Release 管線
├── docs/diagrams/             由 actflow v1.1.0 產出的中英文純向量架構圖（YAML / SVG / 2x PNG）
├── src/                       Go 核心 CLI 原始碼、跨平台單元測試與微基準測試
│   ├── main.go / main_test.go
│   └── internal/
│       ├── svgsafe/           純 Go visioSafeSVG 淨化／展開／文字擷取引擎與 benchmarks
│       ├── doctor/            Win32 COM / 印表機 / 桌面預檢與非 Windows 優雅降級
│       └── visio/             純 Go 頁選、字型別名與字框校準演算法 + Windows go-ole COM
├── examples/                  6 份實體公開測資（SVG + VSD + VSDX）
├── evals/                     可重跑回歸測項（evals.json）與實測留存（eval-record.json）
├── reference/com-notes.md     Visio COM、SVG 相容性與兩階段刪頁維護筆記
├── scripts/                   已硬化之舊版 Python COM 備援腳本
└── tests/                     舊版 Python 備援腳本單元測試
```

---

## 安裝

### 方式一：從 GitHub Releases 下載執行檔並放入 `PATH`（免安裝 Go 與 Python）

1. 前往 [Releases](https://github.com/AcaiHi/using-visio/releases) 下載對應作業系統的二進位檔，重新命名為 `visio-cli`（Windows 為 `visio-cli.exe`）並放至任一已加入 `PATH` 的目錄（例如 `%USERPROFILE%\bin` 或 `~/.local/bin`）。
2. 如需同時作為 Agent Skill 使用，將本專案 clone 至你的 Agent 技能目錄即可。

### 方式二：從原始碼自行編譯並安裝到 `PATH`（需 Go 1.24+）

```bash
git clone https://github.com/AcaiHi/using-visio.git
cd using-visio/src
# 安裝至 GOPATH/bin（確認 $(go env GOPATH)/bin 已加入 PATH）
go build -ldflags "-s -w -X main.version=v1.0.1" -o "$(go env GOPATH)/bin/visio-cli" .   # Windows 請加上 .exe 副檔名

# 選用：執行完整回歸測試與微基準測試
go test -race -cover -v ./...
go test -run=^$ -bench=. -benchmem ./internal/svgsafe
```

裝好之後開一個新對話，直接把 `.svg`、`.vsd` 或 `.vsdx` 丟給 Agent 說「幫我做成無邊界 `.vsd`」就能開始用了。
