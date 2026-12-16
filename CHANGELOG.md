# Changelog

本檔案記錄 `using-visio` 從最初的 Windows Python COM 腳本，經由實戰取證回流、兩階段背景頁刪除修復，一路重構為零 Python 依賴的原生 Go 核心 CLI（`visio-cli`）的完整演進與架構取捨。

---

## [Unreleased]

### Added
- **基礎三角形 `<marker>` 展開為顯式 `<polygon>`（#13）**：於 `internal/svgsafe/markers.go` 新增純 Go 展開引擎，支援 `<line>`、`<polyline>`、`<polygon>` 與 `<path>`（含 `C`/`S`/`Q`/`T`/`A` 切線計算、`markerUnits`、`viewBox`、`orient` 與 `context-stroke`）。`visio-cli convert` 預設啟用（可透過 `--keep-markers` 停用）；`visio-cli sanitize-svg` 可加 `--expand-markers` 離線單獨執行。
- **`Char.Font` / `Char.AsianFont` 鎖定與中英字型別名解析（#13）**：於 `visio-cli convert` 新增 `--font-latin` 與 `--font-asian` 旗標（SVG 來源未指定 `--font-asian` 時亦自動從 `font-family` 擷取第一個 CJK 字型），內建 `ResolveFontID` 雙向別名表（如 `Microsoft JhengHei` ↔ `微軟正黑體`）並於字寬量測前寫入 `visSectionCharacter` 全列。
- **選配 `--calibrate-text` 雙角定錨框 `PinX` 校準（#13）**：於 `internal/svgsafe/text.go` 與 `internal/visio/com_windows.go` 實作雙角極微矩形定錨、`MatchSVGTexts` 單調內容比對，並修正置中／靠右 `LocPinX`、`Para.HorzAlign` 與 `PinX`（校準後即刪除暫存定錨框）。
- **新增公開回歸測資 `examples/cjk-mixed-arrows.svg`**：涵蓋中英混排字型、`marker-end` 箭頭與 `text-anchor="middle"` 多行 `<tspan>`。

### Fixed
- **修復 `fitText` 在公式化 `LocPinX`（`Width*0.5` / `Width`）下的置中位移**：於修改 `Width` 後重讀 `newLocPinX` 並經 `AdjustPinXForWidth` 重算 `PinX`，確保文字框拓寬時對齊錨點零位移。

---

## [1.0.1] - 2026-12-14

### Changed
- **接入共用衛生閘門（`AcaiHi/skill-ci`）**：於 `.github/workflows/ci.yml` 新增 `hygiene` job 執行 `AcaiHi/skill-ci/.github/workflows/skill-hygiene.yml@v1`（#9）。
- **跨平台可攜 `PATH` 命令契約**：改寫 `SKILL.md`、`README.md` 與 `README.en.md`，移除個人目錄與 PowerShell `& $EXE` 探測樣板，統一改為直接透過 `PATH` 呼叫 `visio-cli` 並補齊安裝至 `PATH` 指南；負觸發邊界改以能力語意表述。
- **RFC 5737 測試 IP 規範化**：將 `src/internal/doctor/doctor_test.go` 中的私有網段範例 IP 全面改為 RFC 5737 測試網段（`192.0.2.5`、`198.51.100.50`）。

---

## [1.0.0] - 2026-12-11

**原生 Go 核心重構（`visio-cli`）＋ 完整跨平台測試與雙語文件**：以單一 Go 執行檔（Windows stripped 約 2.85 MB）全面承接 SVG 淨化、環境診斷、無邊界轉換與唯讀檢視，免除 Windows 使用者安裝 Python 與 `comtypes` 的門檻，並讓 `sanitize-svg` 100% 跨平台離線可用（#3、#4、#5、#6、#7、#8）。

### 為什麼從 Python 重構為 Go（架構動機與取捨）

1. **消除執行期依賴摩擦**：原 Python 版要求使用者安裝 Python 3.8+ 與 `comtypes`，在 WSL / Git Bash / PowerShell 混用環境中常遇到直譯器路徑混亂與 `PYTHONIOENCODING` 編碼問題。改用 Go 搭配 `github.com/go-ole/go-ole` 直連 `Visio.InvisibleApp` 與純 Win32 API 後，Windows 端只需單一 `visio-cli.exe` 即可完整運作。
2. **解耦跨平台離線前處理與 Windows COM**：透過 `//go:build windows` 與 `//go:build !windows` 編譯切離，Linux / macOS / Windows 皆可原生執行 `visio-cli sanitize-svg`（106.7 MB/s 淨化吞吐，乾淨快速路徑 804 MB/s）與 `visio-cli doctor`（非 Windows 自動優雅降級提示），4 平台交叉編譯乾淨通過。
3. **原生 Win32 診斷零子程序開銷**：以 `winspool.drv`（`GetDefaultPrinterW` + `GetPrinterW` Level 2）與 Toolhelp32 API 取代 `powershell Get-CimInstance`、`tasklist` 與 `taskkill`，診斷速度從秒級降至毫秒級，同時通過 Go `-race` + `checkptr` 嚴格檢查。
4. **刻意不做的範圍（Explicit Drops）**：
   - 不復原早期封存的簡報插入或圖層淡化功能，維持「只產出與驗證無邊界 Visio 檔」單一職責。
   - 不自動修改使用者的 Windows 預設印表機，只精準診斷離線或網路連接埠風險並給出明確指引。
   - 保留已硬化修復的 `scripts/` 舊版 Python 腳本作為參考與降級備援。

### Added
- **原生 Go CLI `visio-cli`（`src/`）**：
  - `sanitize-svg`：純 Go `visioSafeSVG` 引擎（改寫 `orient="auto-start-reverse"` 與百分比根節點寬高、警告 `<foreignObject>`），支援 `-o`、`--in-place`、`--check`（需改寫回傳 exit 3）與 `--json`。
  - `doctor`（別名 `check-env`）：Win32 COM 登錄檔檢查、`GetDefaultPrinterW`/`GetPrinterW` 網路連接埠（`WSD-*`/`IP_*`/UNC/IPP）與離線偵測、桌面名稱檢查、可選實機啟動 Visio 測試；非 Windows 優雅降級。
  - `convert`：內建 `visioSafeSVG` 預處理＋ `go-ole` 鎖定 STA 執行緒直連 `Visio.InvisibleApp`，執行兩階段頁面刪除、唯一 User 列 `TEXTWIDTH × 1.03` 文字框調整、零頁邊、`ResizeToFitContents`、OLE `.vsd` 另存與 Toolhelp32 `VISIO.EXE` PID 差分清理。
  - `info`：以唯讀副本開啟 `.vsd`/`.vsdx` 輸出頁面、背景頁、尺寸、圖層與圖形文字摘要（支援 `--all`、`--json` 與合法 UTF-8 rune 截斷）。
  - `--version`（`-ldflags "-X main.version=..."`）與任意位置旗標重排（`reorderArgs`）。
- **實體公開測試 Fixtures（`examples/`）**：補齊 5 份真實可重跑測試檔（`bidirectional-arrows.svg`、`input-output-text.svg`、`foreign-object-warning.svg`、`multi-page-architecture.vsd`、`oversized-bg-flow.vsdx`），取代原本指向不存在路徑的空殼測資。
- **高覆蓋率離線測試與微基準測試**：Ubuntu CI `go test -race -cover` 覆蓋率達 `main` 89.9%、`internal/doctor` 100.0%、`internal/svgsafe` 95.6%、`internal/visio` 98.4%；新增 `src/internal/svgsafe/bench_test.go`。
- **自動化 CI/CD 與 4 平台發佈**：升級 `.github/workflows/ci.yml`（Ubuntu + Windows Go vet/race/coverage + 4 平台 Cross-Compile + Python 測試）與 `.github/workflows/release.yml`（推 tag 自動發佈 `windows-amd64`、`darwin-arm64`、`darwin-amd64`、`linux-amd64` 與 `checksums.txt`）。
- **雙語架構圖與完整開源文件**：以 `actflow v1.1.0 --theme clean --strict-uml`（0E/0W）繪製 `docs/diagrams/architecture-{zh,en}.{yaml,svg,png}`；撰寫對稱雙語 `README.md` + `README.en.md`、`evals/evals.json` 與實測紀錄 `evals/eval-record.json`。

### Fixed
- **修復多頁 Visio 檔背景頁殘留 Bug（#5 / #6）**：實機端對端測試 `multi-page-architecture.vsd --page 2` 時，揭露原 Python 版與初版 Go 共同潛藏的順序缺陷——若背景頁索引在最後且仍被尚未刪除的其他前景頁參照，`Page.Delete(0)` 會被 Visio 拒絕。現已抽出 `PlanPageDeletions` 並在 Go 與 Python 兩端改為「先清空所有頁面 `BackPage` → 先刪非目標前景頁 → 最後刪背景頁」，經 Visio 16.0 實測確認輸出僅餘單前景頁且無背景頁。
- **修復 Windows `-race` 下 `checkptr` 越界檢查（#6）**：`internal/doctor/doctor_windows.go` 改用標準 `windows.UTF16PtrToString` 取代固定長度 `unsafe.Slice`，通過 Windows `go test -race` 嚴格檢驗。

---

## [0.2.0] - 2026-12-11

**Python 腳本上游回流與 COM 硬化（#1、#2）**：在進入 Go 重構前，先把真實專案中已驗證的修復完整回流至 Python 基線，讓每個問題單獨收斂驗證。

### Fixed
- **回流 `visioSafeSVG` 至 `scripts/svg_to_vsd.py`**：自動於暫存複本改寫 `<marker orient="auto-start-reverse">` 與根節點百分比 `width`/`height`，並對 `<foreignObject>` 發出警告（不修改來源 SVG）。
- **強制 UTF-8 stdio**：三支 Python 腳本（`check_env.py`、`svg_to_vsd.py`、`vsd_info.py`）統一呼叫 `sys.stdout/stderr.reconfigure(encoding="utf-8", errors="replace")`，消除手動傳遞 `PYTHONIOENCODING=utf-8` 的摩擦。
- **硬化 COM 收尾與避撞**：在 `finally` 補齊 `doc.Saved = True; doc.Close()` 與 `VISIO.EXE` PID 差分清理；`text_width()` 改用唯一暫時 User 列名 `tw_tmp_<uuid>` 避免與來源圖形撞名。
- **預設印表機風險檢查**：`scripts/check_env.py` 新增預設印表機名稱、網路連接埠（`WSD-*`、`IP_*`、UNC）與離線狀態檢查，提前提示切換 `Microsoft Print to PDF`。
- **新增 Python 離線單元測試**：加入 `tests/test_svg_sanitize.py` 於 Ubuntu 與 Windows CI 自動驗證。

---

## [0.1.0] - 2026-10-20

**初始 Python COM 基線**：從早期混合簡報插入與圖層淡化的腳本收斂為單一職責的無邊界 Visio `.vsd` 轉換技能。

### Added
- `2026-10-14`：建立 `scripts/check_env.py`、`scripts/svg_to_vsd.py`、`scripts/vsd_info.py`、`reference/com-notes.md`、`SKILL.md` 與 `MIT LICENSE`，確立「單前景頁 + 去背景頁 + 純文字框 `TEXTWIDTH × 1.03` + 頁邊歸零」四項無邊界核心處理。
- `2026-10-20`：補齊 WSL 呼叫 Windows 宿主 `python.exe` 指引，並納入自動化 CI 與 Release 工作流基線。
