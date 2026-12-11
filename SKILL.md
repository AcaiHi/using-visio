---
name: using-visio
description: >-
  透過內建單一 Go 執行檔 visio-cli，將 SVG 或既有 Visio 檔（.vsd、.vsdx）的指定前景頁轉成無邊界 Visio 檔（預設 .vsd），
  自動先以純 Go visioSafeSVG 改寫 auto-start-reverse 箭頭與百分比寬高，讓 Office 以「插入 → 物件 → 由檔案建立」嵌入時大小剛好等於圖形，
  雙擊可回 Visio 編輯；另提供跨平台離線 SVG 淨化（sanitize-svg）、Win32 環境與離線印表機檢查（doctor）與唯讀檢視（info）。
  當使用者說「svg 轉 vsd」「做成無邊界 vsd」「vsd 插入 Office 有白邊」「要能用 Visio 改的圖」「檢查 Visio 環境」「這個 vsd 裡有什麼」「清理 SVG 給 Visio 匯入」，
  或提供 .svg、.vsd、.vsdx 並要轉成或查看 Visio 檔時使用。
  邊界：只負責產生、淨化與驗證 Visio 檔，不負責放進 Office 文件的哪個位置；從頭繪製 UML 活動圖或流程圖請用 drawing-activity-flows；產生可編輯數學公式請用 using-mathtype。
---

# 無邊界 Visio 檔（`visio-cli`）

把 SVG 或既有 Visio 檔的指定前景頁做成無邊界 Visio 檔：Office 嵌入後的大小剛好等於圖形本身，雙擊可回 Visio 編輯。原生 Go 單一執行檔 `visio-cli` 在 Windows 直連 `Visio.InvisibleApp`（免安裝 Python 與 `comtypes`），並在 Linux / macOS / Windows 皆可離線執行 `sanitize-svg`。

## 執行檔位置（勿用相對路徑 `bin/visio-cli.exe`）

代理人的工作目錄通常位於專案根目錄而非本技能目錄，請一律使用完整路徑呼叫：

- **PowerShell (Windows)**：
  `$EXE = "$HOME\.agents-hub\skills\using-visio\bin\visio-cli.exe"`
  （若未安裝 `.agents-hub`，改用 `"$HOME\.claude\skills\using-visio\bin\visio-cli.exe"`）
- **WSL / Bash（呼叫 Windows Visio COM 時用 `.exe`，離線 `sanitize-svg` 可用原生二進位檔）**：
  `EXE="$HOME/.claude/skills/using-visio/bin/visio-cli"`（Windows COM 需呼叫 Windows 宿主 `visio-cli.exe`）

若本機尚無編譯檔，於本技能 `src/` 目錄執行：
`go build -ldflags "-s -w" -o ../bin/visio-cli.exe .`（macOS / Linux 省略 `.exe`）。

## 依賴說明

- **`convert` / `info` / `doctor`（COM 檢查）**：Windows 10/11 與 Microsoft Visio 桌面版（已註冊 `Visio.InvisibleApp`），**無須 Python 或 `comtypes`**。
- **`sanitize-svg`（離線 SVG 淨化）**：100% 純 Go，Linux / macOS / Windows 皆可零依賴執行。
- **舊版 Python 腳本（`scripts/`）**：仍保留作為備援參考，日常作業一律優先使用 `visio-cli`。

## 工作流程

複製此清單並逐項完成：

```text
- [ ] 1. 執行環境與印表機風險預檢（第一次使用或出錯時）
- [ ] 2. 轉換成無邊界 .vsd（或跨平台先跑 sanitize-svg）
- [ ] 3. 以 info --all 唯讀驗證輸出，不通過就修正後重跑第 2 步
- [ ] 4. 交付檔案路徑與 Office 插入方式
```

1. **檢查環境**：每個工作階段第一次使用，或轉換異常時執行 `& $EXE doctor`（不啟動 Visio 的快檢加 `--quick`）。
   - 若結束碼非 0，先補齊標為 `[MISS]` 的必要項目。
   - 若 `[WARN]` 指出預設印表機為離線或網路連接埠（如 `WSD-*`、`IP_*`、UNC 路徑），提醒使用者先切換預設印表機為「Microsoft Print to PDF」再轉檔，避免 Visio 閃退或卡死。
   - 若 `[WARN]` 指出目前處於非互動桌面（如隔離桌面 / Session 0）且 COM 啟動失敗，請於使用者互動式桌面終端執行。
2. **轉換**：
   - **SVG 來源**：`& $EXE convert flow.svg`（預設輸出 `flow.vsd`）。內建純 Go `visioSafeSVG` 會自動於暫存複本改寫 `orient="auto-start-reverse"` 與百分比 `width`/`height`（不更動原檔），並於偵測到 `<foreignObject>` 時發出警告。
   - **既有 Visio 檔**：先跑 `& $EXE info arch.vsdx --all` 確認頁名、前景頁順序與是否套用背景頁，再執行 `& $EXE convert arch.vsdx --page 2`（省略輸出路徑時預設產出 `arch-tight.vsd`）。`--page` **只計算前景頁**，背景頁不計。
   - **僅離線淨化 SVG（CI / WSL / Linux / macOS）**：`& $EXE sanitize-svg input.svg -o safe.svg` 或 `& $EXE sanitize-svg input.svg --check`（需改寫時回傳結束碼 3）。
3. **驗證**：執行 `& $EXE info <輸出檔> --all`，逐項確認：
   - 只剩 **1 個前景頁**，且顯示 `back_page=none`（沒有任何殘留背景頁）。
   - 文字都在：SVG 來源與原檔 `<text>` 比對；Visio 來源與第 2 步列出的來源頁圖形清單比對。
   - 有缺漏時，修正來源後重跑第 2 步，**通過才交付**。
   - `info` 無法呈現實際視覺折行與排版外觀；若未在 Visio 或 Office 實際目視確認，務必如實告知使用者。
4. **交付**：提供輸出檔路徑，告知在 Office 選「插入 → 物件 → 由檔案建立」選取該檔，嵌入後雙擊即可回 Visio 編輯。並視情況補充：
   - 來源頁原本套用的背景頁內容已刻意排除，不會出現在輸出中。
   - 來源為 `.vsdx`、輸出為 `.vsd` 時，檔案格式已轉為 Office 相容性最高的 OLE `.vsd`（`Visio.Drawing.11`）。

## 命令速查

旗標可放在檔案路徑之前或之後，所有子命令皆支援 `--json`：

```text
visio-cli doctor [--quick] [--json]            # 別名：check-env
visio-cli sanitize-svg <in.svg> [-o <out.svg>] [--in-place] [--check] [--json]
visio-cli convert <in.svg|.vsd|.vsdx> [out.vsd|.vsdx] [--page 1] [--group] [--keep-raw-svg] [--json]
visio-cli info <file.vsd|.vsdx> [--all] [--json]
visio-cli --version
```

- `--group`：SVG 來源保留匯入後的頂層群組（預設拆開一層，方便在 Visio 單獨移動圖形）。
- `--keep-raw-svg`：跳過 `visioSafeSVG` 預處理（僅用於除錯或 A/B 對照）。
- `info` 預設每頁列出前 12 個頂層圖形，加 `--all` 列出全部；不展開群組內子圖形；文字摘要以 Unicode 字元截斷至 30 字，換行與 Visio 軟換行（`U+2028`）轉為空格。

## 無邊界處理四原則

1. **SVG 相容預處理**：自動將 `<marker orient="auto-start-reverse">` 拆為 `orient="auto"` + 旋轉 180 度的 `<id>__rev`（供 `marker-start` 使用），並將百分比根節點 `width`/`height` 換為 `viewBox` 的 `px` 尺寸，避免 Visio Import 直接取消或頁面膨脹成數十吋。
2. **只留目標前景頁**：依前景頁序號定位目標頁，先解除全檔所有頁面的 `BackPage` 參照，再「先刪其餘前景頁、後刪背景頁」，避免 Visio 因殘餘參照拒絕刪除背景頁。
3. **文字框緊縮與防折行**：無框線、無填色、未旋轉的純文字圖形，以唯一名稱暫時 User 列計算 `TEXTWIDTH(TheText) * 1.03` 並維持左／中／右對齊位置；既有 Visio 檔中字寬大於文字框的段落視為刻意折行，保留不動。
4. **零頁邊與收尾防護**：四邊 `Page*Margin` 設為 `0 in` 後呼叫 `ResizeToFitContents()`；結束時設定 `doc.Saved = true` 並透過 Win32 Toolhelp32 PID 差分僅清理本次執行新啟動且殘留的 `VISIO.EXE`。

## 維護參考

修改 Go COM 實作或深入排查 Visio Automation 行為時，參閱 [reference/com-notes.md](reference/com-notes.md)。
