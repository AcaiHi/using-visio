# COM 維護筆記

## 啟動與收尾

- 以 `comtypes.client.CreateObject("Visio.InvisibleApp", dynamic=True)` 啟動不顯示視窗的 Visio 執行個體。
- 設 `AlertResponse = 7`，對提示回答「否」，避免互動對話框阻塞；仍需檢查執行結果。
- 將 `vis.Quit()` 放在 `finally`；完成另存或唯讀查看後，設 `doc.Saved = True` 再關閉文件，避免存檔提示。不得用此設定代替必要的存檔。
- `Quit()` 後程序可能延遲結束。腳本異常中止時，可能殘留命令列帶 `/Automation /Invisible` 的 `VISIO.EXE`；先確認屬於該次自動化且沒有未完成工作，再結束該程序，不要一律結束所有 Visio 程序。

## 開啟與另存

- 唯讀查看使用 `Documents.OpenEx(path, 1 + 2)`：`visOpenCopy`（1）與 `visOpenRO`（2）。
- 修改後另存使用 `Documents.OpenEx(path, 1)`，操作副本，再以 `SaveAsEx(新路徑, 0)` 寫入不同路徑。
- 輸出 `.vsd` 為 OLE 複合檔格式，檔頭為 `D0 CF 11 E0`。Office 插入物件類型為 `Visio.Drawing.11`；`.vsdx` 對應 `Visio.Drawing.15`。

## 頁面與文字

- 以 `not page.Background` 篩出前景頁後才套用 `--page` 的序號。保留目標頁前，先設 `page.BackPage = ""`，再逆序刪除其餘頁面。
- `PageLeftMargin`、`PageRightMargin`、`PageTopMargin`、`PageBottomMargin` 設為 `0 in`，再呼叫 `page.ResizeToFitContents()`。
- SVG 以 `Documents.Add("")` 建立文件，`page.Import(svg)` 取得群組；預設 `Ungroup()` 只拆一層，文字調整則遞迴走訪群組。
- 字寬透過暫時 User 列計算：`AddNamedRow(242, "tw_tmp", 0)`，將 `User.tw_tmp` 公式設為 `TEXTWIDTH(TheText)`，讀取 `ResultIU`，並在 `finally` 用 `DeleteRow(242, row)` 移除。自行改寫時須避免覆蓋既有同名 User 列。
- 純文字圖形寬度調整為字寬 × 1.03，以 `Para.HorzAlign` 保持左、中或右對齊位置；旋轉、框線、填色或受保護圖形可能不處理。

## 輸出參數

`dynamic=True` 呼叫帶輸出參數的方法，如 `page.BoundingBox(flags)` 或部分 `Settings.Get…`，可能出現「無效的參數數目」或取不到輸出值。這類呼叫改用不帶 `dynamic` 的 `CreateObject`，透過型別庫取得方法簽章與輸出參數。
