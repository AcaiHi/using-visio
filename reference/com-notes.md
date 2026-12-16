# Visio COM 與 SVG 維護筆記

本文件記錄 `visio-cli`（Go `go-ole`）與備援 Python 腳本（`comtypes`）操作 Microsoft Visio Automation 時的實戰細節與已知坑點。

## 1. COM 執行緒與生命週期管理

- **STA 執行緒鎖定（Go 必備）**：Visio COM 伺服器採單執行緒 Apartment（STA）。Go 呼叫 `ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED)` 前必須呼叫 `runtime.LockOSThread()` 並於結束時 `UnlockOSThread()`，避免 goroutine 排程切換到不同 OS 執行緒造成 COM 失敗。
- **無頭執行與靜默對話框**：建立 `Visio.InvisibleApp` 後立刻設定 `AlertResponse = 7`（對互動確認視窗自動回答「否」），避免背景作業卡死在彈窗。
- **無殘留收尾**：所有開啟的 `Document` 在 `defer` / `finally` 中一律先設 `doc.Saved = true` 再呼叫 `doc.Close()`，避免 `vis.Quit()` 觸發存檔提示；呼叫 `vis.Quit()` 後再以 **PID 差分清理**（呼叫前先記下所有 `VISIO.EXE` PID，結束等待寬限期 1.5 秒後，只結束本次新啟動且仍存活的 `VISIO.EXE`），絕不誤殺使用者手動開啟的 Visio 視窗。
- **非互動桌面（Session 0 / 隔離桌面）**：Windows 服務或隔離桌面下 `Visio.InvisibleApp` 可能拒絕啟動；`doctor` 透過 `GetThreadDesktop` + `GetUserObjectInformationW` 偵測目前桌面是否為 `Default` 並提前給出警告。

## 2. Windows 預設印表機風險

- Visio 在開啟文件、匯入 SVG 與重算版面時會查詢 Windows 預設印表機驅動。若預設印表機指向離線網路印表機，Visio 會長時間卡死甚至直接閃退。
- 實務上辦公室網路印表機多以 `WSD-*`、`IP_*`、IPv4 連接埠掛載為本機佇列（`Local=True, Network=False`），不能只檢查印表機名稱是否以 `\\` 開頭。
- `visio-cli doctor` 透過純 Win32 `winspool.drv`（`GetDefaultPrinterW` → `OpenPrinterW` → `GetPrinterW` Level 2）直接讀取 `pPortName` 與 `Attributes`（`PRINTER_ATTRIBUTE_WORK_OFFLINE`、`PRINTER_ATTRIBUTE_NETWORK`），精準警告並建議使用者手動切換為 `Microsoft Print to PDF`（工具本身絕不擅自修改系統預設印表機）。

## 3. SVG 匯入相容性（`visioSafeSVG`）

經 Visio 16.0 實測確認多項會導致匯入失敗、箭頭反置或尺寸異常的 SVG 寫法，現已內建於純 Go `internal/svgsafe`（跨平台可用）：

1. **基礎三角形 `<marker>` 展開為顯式 `<polygon>`**：Visio 對部分 `marker-end="url(#...)"` 會誤套至 `BeginArrow` 或反轉箭頭方向。`ExpandMarkers`（`convert` 預設啟用，可用 `--keep-markers` 停用；`sanitize-svg` 加 `--expand-markers` 啟用）解析 `<marker>` 的 `viewBox`、`refX`/`refY`、`markerWidth`/`markerHeight`、`markerUnits`（`userSpaceOnUse` 或 `strokeWidth`）與 `orient`（`auto` / `auto-start-reverse` / 角度），並依 `<line>`、`<polyline>`、`<polygon>` 與 `<path>`（含 `C`/`S`/`Q`/`T`/`A` 切線公式）計算端點切線，將展開後的 `<polygon>` 插入原元素正後方（保留同層群組與 `transform`/`opacity`），同時支援 `fill="context-stroke"` 繼承主線段顏色。開放折線箭頭（`fill="none"`）或圓形等非三角形標記則保留不展開。
2. **`<marker orient="auto-start-reverse">`**：直接觸發 Visio `COMError (-2147352567): 取消`。若有未展開的 `marker-start` 參照，改寫為 `orient="auto"` 並複製旋轉 180° 的 `<id>__rev`；若參照皆已展開，則僅清理為 `orient="auto"` 不產生多餘 `__rev`。
3. **百分比根節點寬高（`width="100%"` / `height="100%"`）**：Visio 匯入時會將頁面暴增至數十吋。改由 `viewBox` 擷取數值寬高替換為明確 `px`（例如 `width="420px" height="140px"`）。
4. **`<foreignObject>`**：Visio SVG 匯入會丟棄其中 HTML 文字，偵測到時發出警告建議改用標準 `<text>`。

## 4. 頁面篩選與兩階段刪除

- 篩選 `--page` 時一律先排除 `page.Background == true`，僅依前景頁序號定位目標頁。
- **關鍵坑點（兩階段刪除）**：若文件含多前景頁且共用背景頁，單純由後往前呼叫 `page.Delete(0)` 時，當背景頁仍被尚未刪除的其他前景頁參照，Visio 會靜默拒絕刪除該背景頁，導致輸出殘留多餘背景頁。
- **正確做法**：先遍歷全檔所有頁面將 `BackPage` 清空為 `""`，再依照 `PlanPageDeletions` 順序「先刪所有非目標前景頁，最後才刪背景頁」。

## 5. 字型鎖定、`text-anchor` `PinX` 校準與文字框緊縮

- **中英雙字型鎖定（`Char.Font` + `Char.AsianFont`）**：
  - Visio 匯入 SVG 如 `font-family="Times New Roman, Microsoft JhengHei, sans-serif"` 時，僅把第一個西文字型寫入 `Char.Font`（Col 0），而 `visSectionCharacter`（Section 3）全列之 `Char.AsianFont`（`visCharacterAsianFont`，Col 51）皆維持 `0`，導致所有中文退回 `PMingLiU`（新細明體）。
  - 繁體中文 Windows 版 Visio 的 `doc.Fonts` 名稱多為本地化字串（如 `"微軟正黑體"`、`"標楷體"`、`"新細明體"`），而 SVG 通常寫英文 CSS 名稱（`"Microsoft JhengHei"`、`"DFKai-SB"`、`"PMingLiU"`）。`ResolveFontID` 內建雙向別名表，並透過 `CellsU("Char.AsianFont").Column` 動態取得欄索引（fallback `51`），在**文字框量測之前**遞迴全群組對每個 Character row 寫入 `FormulaForceU`。
- **雙角定錨框 `PinX` 校準（`--calibrate-text`）**：
  - Visio 匯入含中文與 `<tspan>` 的 `<text text-anchor="middle|end">` 時常誤算字寬而將 `PinX` 右移 `0.2–0.35 in`。
  - 啟用 `--calibrate-text` 時，於暫存 SVG 尾端注入兩枚 `0.1 x 0.1` 細白框定錨矩形（`stroke="#FFFFFF" stroke-width="0.05"`，避免 `fill="none" stroke="none"` 被 Visio 忽略），匯入後讀取其 `PinX` (`ax1`, `ax2`) 算出線性比例 `a_scale = (ax2 - ax1) / (vw - 0.2)` 與偏移，立即刪除兩枚暫存矩形；再於不保留頂層群組時先攤平含文字的巢狀群組（使 `Parent.ObjectType == 14`、`visObjTypePage`），透過 `MatchSVGTexts` 單調內容比對後設定 `LocPinX`、`Para.HorzAlign`（全段落列）與精確 `PinX`（若仍在群組內則扣除上層群組 `PinX - LocPinX`）。
- **文字框緊縮與 `LocPinX` 公式陷阱**：
  - 透過唯一名稱暫時 User 列（`tw_tmp_<8hex>`）計算 `TEXTWIDTH(TheText) * 1.03`。
  - **關鍵坑點**：若圖形 `LocPinX` 設為公式（例如 `Width*0.5` 或 `Width`），改寫 `Width` 會同步改變 Visio 算出的 `LocPinX`。因此必須在寫入新 `Width` **之後**重讀 `newLocPinX`，再計算 `oldLeft + shift + newLocPinX` 寫入 `PinX`，才能確保置中與靠右文字中心／右緣零位移。

## 6. 頁面邊界與 OLE 格式

- 頁邊歸零：將 `PageLeftMargin`、`PageRightMargin`、`PageTopMargin`、`PageBottomMargin` 設為 `"0 in"` 後呼叫 `page.ResizeToFitContents()`。
- 唯讀開啟：`Documents.OpenEx(path, 1 + 2)`（`visOpenCopy` + `visOpenRO`）；轉換開啟：`Documents.OpenEx(path, 1)`（`visOpenCopy`）；另存：`doc.SaveAsEx(outAbs, 0)`。
- 輸出格式：`.vsd` 為 OLE 複合檔（檔頭魔數 `D0 CF 11 E0`，對應 Office `Visio.Drawing.11`）；`.vsdx` 對應 `Visio.Drawing.15`。
- 帶 out 參數的 COM 方法（如 `page.BoundingBox(flags)`）：在 Python `comtypes` 需關閉 `dynamic=True`，在 Go `go-ole` 則需以 `VT_BYREF` variant 傳入指標；目前 `visio-cli` 全流程皆無需呼叫此類方法。
