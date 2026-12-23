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

經 Visio 16.0 實測確認兩項會導致匯入失敗或尺寸異常的合法 SVG 2 寫法，現已內建於純 Go `internal/svgsafe`（跨平台可用）：

1. **`<marker orient="auto-start-reverse">`**：直接觸發 Visio `COMError (-2147352567): 取消`。改寫為 `orient="auto"`，並複製一份帶 `<g transform="rotate(180 refX refY)">` 的 `<id>__rev` marker，將所有 `marker-start`（含 XML 屬性與 CSS `style`）重導至 `#<id>__rev`，`marker-end` 維持指向原 `#<id>`。
2. **百分比根節點寬高（`width="100%"` / `height="100%"`）**：Visio 匯入時會將頁面暴增至數十吋。改由 `viewBox` 擷取數值寬高替換為明確 `px`（例如 `width="420px" height="140px"`）。
3. **`<foreignObject>`**：Visio SVG 匯入會丟棄其中 HTML 文字，偵測到時發出警告建議改用標準 `<text>`。

## 4. 頁面篩選與兩階段刪除

- 篩選 `--page` 時一律先排除 `page.Background == true`，僅依前景頁序號定位目標頁。
- **關鍵坑點（兩階段刪除）**：若文件含多前景頁且共用背景頁，單純由後往前呼叫 `page.Delete(0)` 時，當背景頁仍被尚未刪除的其他前景頁參照，Visio 會靜默拒絕刪除該背景頁，導致輸出殘留多餘背景頁。
- **正確做法**：先遍歷全檔所有頁面將 `BackPage` 清空為 `""`，再依照 `PlanPageDeletions` 順序「先刪所有非目標前景頁，最後才刪背景頁」。

## 5. 頁面邊界、文字框與 OLE 格式

- 頁邊歸零：將 `PageLeftMargin`、`PageRightMargin`、`PageTopMargin`、`PageBottomMargin` 設為 `"0 in"` 後呼叫 `page.ResizeToFitContents()`。
- 字寬重算與 `LocPinX` 公式連動：透過唯一名稱暫時 User 列（`tw_tmp_<8hex>`，避免與來源圖形既有 User 列撞名）於 `visSectionUser`（242）寫入公式 `TEXTWIDTH(TheText)`，讀回 `ResultIU` 後於 `defer`/`finally` 刪除該列；純文字圖形寬度設為 `tw * 1.03` 並依 `Para.HorzAlign`（0 左 / 1 中 / 2 右）平移 `PinX` 維持原本對齊錨點。**關鍵坑點**：Visio 匯入 SVG `<text>` 時常將 `LocPinX` 設為公式（如 `Width*0.5` 或 `Width`）而非固定常數；因此 Go 實作必須先讀 `oldPinX` 與 `oldLocPinX` 算出左邊界，經 `FitTextBoxWidth` 寫入新 `Width` 後**重新讀取**實際生效的 `newLocPinX`，再呼叫 `ReanchorPinX` 重算 `PinX`（與 `scripts/svg_to_vsd.py` 順序一致），否則置中／靠右文字會水平偏移 `oldLocPinX - newLocPinX`。
- 唯讀開啟：`Documents.OpenEx(path, 1 + 2)`（`visOpenCopy` + `visOpenRO`）；轉換開啟：`Documents.OpenEx(path, 1)`（`visOpenCopy`）；另存：`doc.SaveAsEx(outAbs, 0)`。
- 輸出格式：`.vsd` 為 OLE 複合檔（檔頭魔數 `D0 CF 11 E0`，對應 Office `Visio.Drawing.11`）；`.vsdx` 對應 `Visio.Drawing.15`。
- 帶 out 參數的 COM 方法（如 `page.BoundingBox(flags)`）：在 Python `comtypes` 需關閉 `dynamic=True`，在 Go `go-ole` 則需以 `VT_BYREF` variant 傳入指標；目前 `visio-cli` 全流程皆無需呼叫此類方法。
