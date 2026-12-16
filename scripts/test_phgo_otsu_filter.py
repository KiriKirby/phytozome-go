import importlib.util
import sys
import tempfile
import unittest
from pathlib import Path

from openpyxl import Workbook, load_workbook


MODULE_PATH = Path(__file__).with_name("phgo_otsu_filter.py")
SPEC = importlib.util.spec_from_file_location("phgo_otsu_filter", MODULE_PATH)
MODULE = importlib.util.module_from_spec(SPEC)
assert SPEC and SPEC.loader
sys.modules[SPEC.name] = MODULE
SPEC.loader.exec_module(MODULE)


class OtsuThresholdTests(unittest.TestCase):
    def test_uses_lowest_point_on_optimal_plateau(self):
        self.assertEqual(MODULE.otsu_threshold([10, 10, 90, 90]), 11.0)

    def test_clamps_input_range(self):
        threshold = MODULE.otsu_threshold([-5, 20, 120])
        self.assertGreaterEqual(threshold, 0.0)
        self.assertLessEqual(threshold, 99.0)

    def test_run_accepts_an_existing_empty_destination(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            stage1 = root / "1"
            stage2 = root / "2"
            protein = stage1 / "PAL"
            protein.mkdir(parents=True)
            stage2.mkdir()
            workbook = Workbook()
            sheet = workbook.active
            sheet.title = "BLAST Results"
            sheet.append(["geneid", "identity (%)", "align_len / query_length (%)"])
            sheet.append(["P1", 90, 90])
            workbook.save(protein / "Sp.xlsx")
            (protein / "Sp.fasta").write_text(">P1\nMPEPTIDE\n", encoding="utf-8")

            results = MODULE.run(stage1, stage2)

            self.assertEqual(len(results), 1)
            self.assertTrue((stage2 / "PAL" / "mix.xlsx").exists())
            self.assertEqual(load_workbook(stage2 / "PAL" / "Sp.xlsx")["BLAST Results"]["A2"].value, "P1")

    def test_duplicate_ids_keep_the_fasta_record_for_the_corresponding_row(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            stage1 = root / "1"
            stage2 = root / "2"
            protein = stage1 / "PAL"
            protein.mkdir(parents=True)
            workbook = Workbook()
            sheet = workbook.active
            sheet.title = "BLAST Results"
            sheet.append(["subject_id", "identity (%)", "align_len / query_length (%)"])
            sheet.append(["P1", 10, 10])
            sheet.append(["P1", 90, 90])
            workbook.save(protein / "Sp.xlsx")
            (protein / "Sp.fasta").write_text(">P1\nAAAA\n>P1\nBBBB\n", encoding="utf-8")

            results = MODULE.run(stage1, stage2)

            self.assertEqual(results[0].retained, 1)
            self.assertEqual(results[0].fasta_retained, 1)
            self.assertEqual(MODULE.parse_fasta(stage2 / "PAL" / "Sp.fasta"), [(">P1", "BBBB")])

    def test_chinese_report_includes_overall_and_family_totals(self):
        item = MODULE.FileResult(
            protein="PAL",
            workbook="Sp.xlsx",
            identity_otsu=20,
            identity_threshold=20,
            coverage_otsu=30,
            coverage_threshold=30,
            total=10,
            retained=7,
            removed=3,
            fasta_total=10,
            fasta_retained=7,
            unmatched_fasta_ids=[],
        )
        report = MODULE.chinese_report([item])
        self.assertIn("总计：1 个物种工作簿；Excel 10 条，保留 7 条", report)
        self.assertIn("PAL：Excel 10 条，保留 7 条", report)


if __name__ == "__main__":
    unittest.main()
