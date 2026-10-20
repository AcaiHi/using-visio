---
name: using-visio
description: 將 SVG 或既有 Visio 檔（.vsd、.vsdx）的指定前景頁轉成無邊界的 Visio 檔，預設輸出 .vsd，讓 Office 以「插入 → 物件 → 由檔案建立」嵌入時大小剛好等於圖形（等同在 Visio 全選複製貼上），雙擊可回 Visio 編輯；附環境檢查與唯讀查看。當使用者說「svg 轉 vsd」「做成無邊界 vsd」「vsd 插入 Office 有白邊」「要能用 Visio 改的圖」「檢查 Visio 環境」「這個 vsd 裡有什麼」，或提供 .svg、.vsd、.vsdx 並要轉成或查看 Visio 檔時使用。只負責產生與驗證 Visio 檔，不負責放進文件的哪個位置。
---

# 無邊界 Visio 檔

把 SVG 或既有 Visio 檔的一個前景頁做成無邊界的 Visio 檔：Office 插入後的大小等於圖形本身，雙擊可回 Visio 編輯。

## 依賴與執行環境（WSL / Windows）

- **依賴**：Windows 宿主、Visio、Python 3.8 以上、`comtypes`（`pip install comtypes`）。
- **Windows 原生環境（PowerShell / CMD / Git Bash）**：
  直接使用 `python $SKILL/scripts/...`。在 Git Bash 執行時，指令前加 `PYTHONIOENCODING=utf-8`，中文輸出才不會變亂碼。
- **WSL (Linux) 環境**：
  因為需要 Windows 的 COM 自動化接口來操作 Visio，**必須使用 Windows 宿主的 Python（`python.exe`）執行腳本**：
  ```bash
  # 在 WSL 中使用 Windows Python 執行腳本：
  python.exe "$SKILL/scripts/svg_to_vsd.py" 流程.svg
  # 若路徑在 /mnt/c/...，建議在 Windows 可存取的目錄執行
  ```
  `$SKILL` 指本檔所在目錄。

## 工作流程

複製此清單並逐項完成：

```text
- [ ] 1. 檢查環境（第一次使用或出錯時）
- [ ] 2. 轉換成無邊界 vsd
- [ ] 3. 驗證輸出，不通過就修正後重跑第 2 步
- [ ] 4. 交付路徑與插入方式
```

1. **檢查環境**：每個工作階段第一次使用，或腳本出錯時執行 `python $SKILL/scripts/check_env.py`。結束碼不是 0 時，先補齊標為「缺少」的項目。
2. **轉換**：
   - SVG：`python $SKILL/scripts/svg_to_vsd.py 流程.svg`，輸出 `流程.vsd`。
   - 既有 Visio 檔：先執行 `vsd_info.py 架構.vsdx --all`，看要哪一頁、它套用了哪個背景頁。再執行 `python $SKILL/scripts/svg_to_vsd.py 架構.vsdx --page 2`，輸出 `架構-tight.vsd`。`-tight` 就是無邊界版本，加上它是為了不和原檔同名。`--page` 只算前景頁，背景頁不計，例如 `--page 2` 是第二個前景頁。
3. **驗證**：`python $SKILL/scripts/vsd_info.py <輸出檔> --all`，確認：
   - 只有一頁，顯示「套用背景頁=無」。
   - 文字都在。SVG 輸入就和原檔的 `<text>` 比對；Visio 輸入就和第 2 步列出的來源頁圖形清單比對。
   - 有缺漏時，修正來源後重跑第 2 步，**通過才交付**。
   - `vsd_info.py` 看不出折行和外觀。這兩項沒在 Visio 或 Office 裡看過，就告訴使用者還沒確認。
4. **交付**：給使用者輸出檔的路徑，告知在 Office 選「插入 → 物件 → 由檔案建立」選這個檔案；插入後雙擊就能用 Visio 編輯。另外視情況提醒：
   - 來源頁有套用背景頁時，背景頁的內容沒有帶過來。
   - 輸入是 .vsdx、輸出是 .vsd 時，格式已經變了。

## 腳本

直接執行，不用讀。輸入檔都不會被修改。

```text
python $SKILL/scripts/check_env.py [--quick]
python $SKILL/scripts/svg_to_vsd.py <輸入.svg|.vsd|.vsdx> [輸出.vsd|.vsdx] [--page 1] [--group]
python $SKILL/scripts/vsd_info.py <檔案.vsd|.vsdx> [--all]
```

- `check_env.py`：檢查 Python、comtypes、Visio 是否註冊並能啟動；Office 應用程式列為選用。`--quick` 只查登錄檔，不啟動 Visio。
- `svg_to_vsd.py`：輸出副檔名決定格式，預設 `.vsd`，只有使用者要 `.vsdx` 時才指定。`--group` 保留 SVG 匯入後的整個群組（預設拆開一層，圖形可單獨移動）。
- `vsd_info.py`：列出每頁的名稱，是前景頁還是背景頁，前景頁套用的背景頁，以及大小（吋）、圖層、圖形數；另列頂層圖形的名稱和文字摘要。不列群組內的圖形；文字摘要最多 30 字，換行和 Visio 的軟換行都會顯示成空格。

## 無邊界的處理

Office 插入 Visio 檔時，範圍比全選貼上大，原因有三個。`svg_to_vsd.py` 都已處理；遇到結果不符或要修改腳本時，用來判斷問題出在哪：

1. **顯示錯頁**：插入顯示的是存檔時正在看的那一頁，不一定是第 1 頁。→ 只保留指定的前景頁。
2. **背景頁撐大範圍**：背景頁的圖形會算進插入範圍，貼上則不會。→ 解除背景頁並刪除。**背景頁上的內容不會出現在輸出裡**；需要的話，先在來源檔移到前景頁。
3. **文字框比字寬**：範圍算的是文字框，不是看得到的字。→ 無框線、無填色、未旋轉的純文字圖形，寬度設成字寬 × 1.03，並保留左、中、右對齊位置。輸入是既有 Visio 檔時，字寬超過文字框的段落視為刻意折行，不調整。

另外把頁面邊界設為 0，並把頁面縮到剛好包住圖形，在 Visio 裡打開也沒有多餘空白。

## SVG 匯入

- `<text>` 匯入後仍是 Visio 文字，可以直接改字；字型會保留。已經轉成路徑的字不能改。
- 匯入時文字框剛好等於字寬，會折行。腳本把 SVG 的每個純文字圖形都調整到字寬 × 1.03。
- 多行 `<tspan>`、漸層、遮罩還沒測過；遇到時在 Visio 打開輸出檔看一次。

## 維護

修改腳本或自己寫 Visio COM 程式時，才讀 [reference/com-notes.md](reference/com-notes.md)。
