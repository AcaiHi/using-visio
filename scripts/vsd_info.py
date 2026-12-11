"""vsd_info.py — 唯讀查看 Visio 檔：每頁的名稱、大小、圖形數、圖層，以及前幾個圖形的名稱與文字。

用法：python vsd_info.py <檔案.vsd|.vsdx> [--all]     （--all 列出全部圖形）
依賴：Windows、Visio、comtypes。檔案以唯讀副本開啟，不會被修改。
"""
import csv
import io
import subprocess
import sys
import time
from pathlib import Path

if hasattr(sys.stdout, "reconfigure"):
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")
if hasattr(sys.stderr, "reconfigure"):
    sys.stderr.reconfigure(encoding="utf-8", errors="replace")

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


def _visio_pids() -> set:
    if sys.platform != "win32":
        return set()
    try:
        out = subprocess.check_output(
            ["tasklist", "/FI", "IMAGENAME eq VISIO.EXE", "/FO", "CSV", "/NH"],
            text=True,
            encoding="utf-8",
            errors="replace",
            stderr=subprocess.DEVNULL,
        )
    except Exception:
        return set()
    pids = set()
    for row in csv.reader(io.StringIO(out)):
        if len(row) >= 2 and row[0].lower() == "visio.exe":
            try:
                pids.add(int(row[1]))
            except ValueError:
                pass
    return pids


def _cleanup_new_visio(before_pids: set, grace_sec: float = 1.5) -> None:
    if sys.platform != "win32":
        return
    deadline = time.monotonic() + grace_sec
    while time.monotonic() < deadline:
        if not (_visio_pids() - before_pids):
            return
        time.sleep(0.2)
    for pid in sorted(_visio_pids() - before_pids):
        try:
            subprocess.run(
                ["taskkill", "/F", "/PID", str(pid)],
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
                check=False,
            )
        except Exception:
            pass


def main():
    args = [a for a in sys.argv[1:] if not a.startswith("--")]
    if len(args) != 1:
        sys.exit(__doc__)
    path = Path(args[0]).resolve()
    if not path.exists():
        sys.exit(f"找不到檔案：{path}")
    try:
        import comtypes.client
    except ImportError:
        sys.exit("需要 comtypes：pip install comtypes")

    before_pids = _visio_pids()
    vis = None
    doc = None
    try:
        vis = comtypes.client.CreateObject("Visio.InvisibleApp", dynamic=True)
        vis.AlertResponse = 7
        doc = vis.Documents.OpenEx(str(path), 1 + 2)          # visOpenCopy + visOpenRO
        for pg in doc.Pages:
            w = pg.PageSheet.CellsU("PageWidth").ResultIU
            h = pg.PageSheet.CellsU("PageHeight").ResultIU
            layers = [pg.Layers.Item(i).Name for i in range(1, pg.Layers.Count + 1)]
            back = backpage(pg)
            kind = "背景頁" if pg.Background else f"前景頁 套用背景頁={back or '無'}"
            print(f"頁 {pg.Index}「{pg.Name}」 {kind} 大小={w:.2f}×{h:.2f} 吋 圖形={pg.Shapes.Count} 圖層={layers}")
            for i, sh in enumerate(pg.Shapes, 1):
                if i > SHOW and "--all" not in sys.argv:
                    print("   …（--all 看全部）")
                    break
                ly = [sh.Layer(j).Name for j in range(1, sh.LayerCount + 1)]
                print(f"   {sh.Name:<24} {flat(sh.Text)[:30]!r:<34} 圖層={ly}")
    finally:
        if doc is not None:
            try:
                doc.Saved = True
                doc.Close()
            except Exception:
                pass
        if vis is not None:
            try:
                vis.Quit()
            except Exception:
                pass
        _cleanup_new_visio(before_pids)


if __name__ == "__main__":
    main()
