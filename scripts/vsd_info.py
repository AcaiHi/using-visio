"""vsd_info.py — 唯讀查看 Visio 檔：每頁的名稱、大小、圖形數、圖層，以及前幾個圖形的名稱與文字。

用法：python vsd_info.py <檔案.vsd|.vsdx> [--all]     （--all 列出全部圖形）
依賴：Windows、Visio、comtypes。檔案以唯讀副本開啟，不會被修改。
"""
import sys
from pathlib import Path

SHOW = 12   # 每頁預設列出的圖形數


def flat(text):
    """換行與 Visio 的軟換行（U+2028）都顯示成空格，讓每個圖形只佔一行。"""
    return text.replace("\n", " ").replace("\u2028", " ")


def backpage(pg):
    """前景頁套用的背景頁名稱；沒有時回傳空字串。"""
    try:
        b = pg.BackPage
        return b if isinstance(b, str) else (b.Name if b else "")
    except Exception:
        return ""


def main():
    args = [a for a in sys.argv[1:] if not a.startswith("--")]
    if len(args) != 1: sys.exit(__doc__)
    path = Path(args[0]).resolve()
    if not path.exists(): sys.exit(f"找不到檔案：{path}")
    try:
        import comtypes.client
    except ImportError:
        sys.exit("需要 comtypes：pip install comtypes")
    vis = comtypes.client.CreateObject("Visio.InvisibleApp", dynamic=True)
    vis.AlertResponse = 7
    try:
        doc = vis.Documents.OpenEx(str(path), 1 + 2)          # visOpenCopy + visOpenRO
        for pg in doc.Pages:
            w = pg.PageSheet.CellsU("PageWidth").ResultIU; h = pg.PageSheet.CellsU("PageHeight").ResultIU
            layers = [pg.Layers.Item(i).Name for i in range(1, pg.Layers.Count + 1)]
            back = backpage(pg)
            kind = "背景頁" if pg.Background else f"前景頁 套用背景頁={back or '無'}"
            print(f"頁 {pg.Index}「{pg.Name}」 {kind} 大小={w:.2f}×{h:.2f} 吋 圖形={pg.Shapes.Count} 圖層={layers}")
            for i, sh in enumerate(pg.Shapes, 1):
                if i > SHOW and "--all" not in sys.argv: print("   …（--all 看全部）"); break
                ly = [sh.Layer(j).Name for j in range(1, sh.LayerCount + 1)]
                print(f"   {sh.Name:<24} {flat(sh.Text)[:30]!r:<34} 圖層={ly}")
        doc.Saved = True; doc.Close()
    finally:
        vis.Quit()


if __name__ == "__main__":
    main()
