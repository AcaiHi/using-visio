import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "scripts"))
import check_env
import svg_to_vsd


class TestVisioSafeSVG(unittest.TestCase):
    def test_rewrites_auto_start_reverse_marker_and_references(self):
        src = (
            '<svg xmlns="http://www.w3.org/2000/svg" width="200px" height="100px">'
            "<defs>"
            '<marker id="arrow" viewBox="0 0 10 10" refX="5" refY="5" orient="auto-start-reverse">'
            '<path d="M 0 0 L 10 5 L 0 10 z"/>'
            "</marker>"
            "</defs>"
            '<line x1="10" y1="50" x2="190" y2="50" marker-start="url(#arrow)" marker-end="url(#arrow)"/>'
            "</svg>"
        )
        fixed, changed, warnings = svg_to_vsd.visio_safe_svg(src)
        self.assertTrue(changed)
        self.assertEqual(warnings, [])
        self.assertNotIn("auto-start-reverse", fixed)
        self.assertIn('id="arrow"', fixed)
        self.assertIn('id="arrow__rev"', fixed)
        self.assertIn('transform="rotate(180 5 5)"', fixed)
        self.assertIn('marker-start="url(#arrow__rev)"', fixed)
        self.assertIn('marker-end="url(#arrow)"', fixed)

    def test_rewrites_percentage_root_dimensions_using_viewbox(self):
        src = '<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100%" viewBox="0 0 640 360"><rect width="100" height="50"/></svg>'
        fixed, changed, warnings = svg_to_vsd.visio_safe_svg(src)
        self.assertTrue(changed)
        self.assertEqual(warnings, [])
        self.assertIn('width="640px" height="360px"', fixed)
        self.assertNotIn('width="100%"', fixed)
        self.assertNotIn('height="100%"', fixed)

    def test_clean_svg_is_unchanged(self):
        src = '<svg xmlns="http://www.w3.org/2000/svg" width="320px" height="180px"><text x="10" y="20">Hello</text></svg>'
        fixed, changed, warnings = svg_to_vsd.visio_safe_svg(src)
        self.assertFalse(changed)
        self.assertEqual(warnings, [])
        self.assertEqual(fixed, src)

    def test_warns_on_foreign_object(self):
        src = '<svg width="100px" height="100px"><foreignObject width="50" height="50"><div>Hi</div></foreignObject></svg>'
        _, _, warnings = svg_to_vsd.visio_safe_svg(src)
        self.assertEqual(len(warnings), 1)
        self.assertIn("foreignObject", warnings[0])

    def test_printer_risk_hint_detects_network_printer(self):
        hint = check_env._printer_risk_hint(r"\\print-server\LaserJet")
        self.assertIn("Microsoft Print to PDF", hint)
        wsd_hint = check_env._printer_risk_hint("Office Printer", port_name="WSD-1234-5678")
        self.assertIn("網路連接埠", wsd_hint)
        offline_hint = check_env._printer_risk_hint("Local Printer", work_offline=True)
        self.assertIn("離線狀態", offline_hint)
        pdf_hint = check_env._printer_risk_hint("Microsoft Print to PDF", port_name="PORTPROMPT:")
        self.assertEqual(pdf_hint, "")
        empty_hint = check_env._printer_risk_hint("")
        self.assertIn("尚未設定預設印表機", empty_hint)


if __name__ == "__main__":
    unittest.main()
