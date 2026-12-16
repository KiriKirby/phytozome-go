"""Apply the documented two-metric Otsu filter to PHgo BLAST exports.

The script preserves each source workbook, adds only a light-red fill to rows
rejected by both metrics, removes matching records from FASTA, and creates
plain value-only ``mix.xlsx``/``mix.fasta`` files per protein directory.

Install the workbook dependency with ``python -m pip install -r
scripts/requirements-phgo-otsu.txt`` before running this script.
"""

from __future__ import annotations

import argparse
import json
import math
import shutil
from collections import defaultdict
from dataclasses import asdict, dataclass
from pathlib import Path
from typing import Iterable

from openpyxl import Workbook, load_workbook
from openpyxl.styles import PatternFill

IDENTITY_HEADER = "identity (%)"
COVERAGE_HEADER = "align_len / query_length (%)"
LIGHT_RED = PatternFill(fill_type="solid", fgColor="FFC7CE")


@dataclass
class FileResult:
    protein: str
    workbook: str
    identity_otsu: float
    identity_threshold: float
    coverage_otsu: float
    coverage_threshold: float
    total: int
    retained: int
    removed: int
    fasta_total: int
    fasta_retained: int
    unmatched_fasta_ids: list[str]


def otsu_threshold(values: Iterable[float]) -> float:
    histogram = [0] * 100
    count = 0
    for raw in values:
        value = max(0.0, min(100.0, float(raw)))
        index = min(99, int(math.floor(value)))
        histogram[index] += 1
        count += 1
    if count < 2 or sum(1 for item in histogram if item) < 2:
        return 0.0
    total_sum = sum(index * frequency for index, frequency in enumerate(histogram))
    low_weight = 0
    low_sum = 0.0
    best_variance = -1.0
    best_threshold = 0
    for threshold in range(99):
        frequency = histogram[threshold]
        low_weight += frequency
        low_sum += threshold * frequency
        high_weight = count - low_weight
        if low_weight == 0 or high_weight == 0:
            continue
        low_mean = low_sum / low_weight
        high_mean = (total_sum - low_sum) / high_weight
        between = low_weight * high_weight * (low_mean - high_mean) ** 2
        tolerance = max(1.0, abs(best_variance)) * 1e-12
        if between > best_variance + tolerance:
            best_variance = between
            best_threshold = threshold
    # The cumulative low class includes the threshold bin. The first value in
    # the high class is therefore the next 1% bin, which aligns with the
    # documented keep rule (value >= threshold).
    return float(best_threshold + 1)


def normalize_header(value: object) -> str:
    return " ".join(str(value or "").strip().lower().split())


def parse_fasta(path: Path) -> list[tuple[str, str]]:
    records: list[tuple[str, str]] = []
    header = ""
    sequence: list[str] = []
    for line in path.read_text(encoding="utf-8").splitlines():
        if line.startswith(">"):
            if header:
                records.append((header, "".join(sequence)))
            header, sequence = line, []
        elif header:
            sequence.append(line.strip())
    if header:
        records.append((header, "".join(sequence)))
    return records


def fasta_id(header: str) -> str:
    value = header.lstrip(">").strip().split()[0]
    if "|" in value:
        value = value.rsplit("|", 1)[1]
    if "(" in value:
        value = value.split("(", 1)[0]
    return value.strip().lower()


def write_fasta(path: Path, records: Iterable[tuple[str, str]], width: int = 70) -> None:
    with path.open("w", encoding="utf-8", newline="\n") as handle:
        for header, sequence in records:
            handle.write(header.rstrip() + "\n")
            for start in range(0, len(sequence), width):
                handle.write(sequence[start : start + width] + "\n")


def value_id(row: tuple[object, ...], indexes: list[int]) -> str:
    for index in indexes:
        if 0 <= index < len(row) and row[index] not in (None, ""):
            return str(row[index]).strip().lower()
    return ""


def process_workbook(
    path: Path,
) -> tuple[FileResult, list[tuple[object, ...]], list[tuple[object, ...]], list[tuple[str, str]]]:
    workbook = load_workbook(path)
    sheet = workbook["BLAST Results"]
    headers = [normalize_header(cell.value) for cell in sheet[1]]
    header_index = {header: index for index, header in enumerate(headers)}
    if IDENTITY_HEADER not in header_index or COVERAGE_HEADER not in header_index:
        raise ValueError(f"{path}: required BLAST metric columns were not found")
    identity_index = header_index[IDENTITY_HEADER]
    coverage_index = header_index[COVERAGE_HEADER]
    # PHgo BLAST exports expose the preferred hit ID as ``protein``. Keep the
    # secondary identifiers for source/database variants and older exports.
    id_indexes = [
        header_index[name]
        for name in ("protein", "subject_id", "sequence_id", "transcript_id", "geneid", "target_id")
        if name in header_index
    ]
    if not id_indexes:
        raise ValueError(f"{path}: no hit identifier column was found for matching FASTA records")
    rows = [tuple(cell.value for cell in row) for row in sheet.iter_rows(min_row=2)]
    identities = [float(row[identity_index] or 0) for row in rows]
    coverages = [float(row[coverage_index] or 0) for row in rows]
    identity_otsu = otsu_threshold(identities)
    coverage_otsu = otsu_threshold(coverages)
    identity_threshold = min(identity_otsu, 40.0)
    coverage_threshold = min(coverage_otsu, 80.0)
    keep = [identity >= identity_threshold or coverage >= coverage_threshold for identity, coverage in zip(identities, coverages)]
    for row_number, retained in enumerate(keep, start=2):
        if not retained:
            for cell in sheet[row_number]:
                cell.fill = LIGHT_RED
    workbook.save(path)

    accepted_rows = [row for row, retained in zip(rows, keep) if retained]
    row_keep_by_id: dict[str, list[bool]] = defaultdict(list)
    for row, retained in zip(rows, keep):
        row_id = value_id(row, id_indexes)
        if row_id:
            row_keep_by_id[row_id].append(retained)
    row_keep_offsets: dict[str, int] = defaultdict(int)
    fasta_path = path.with_suffix(".fasta")
    fasta_records = parse_fasta(fasta_path) if fasta_path.exists() else []
    retained_fasta: list[tuple[str, str]] = []
    unmatched: list[str] = []
    for record in fasta_records:
        record_id = fasta_id(record[0])
        decisions = row_keep_by_id.get(record_id, [])
        offset = row_keep_offsets[record_id]
        if offset < len(decisions):
            if decisions[offset]:
                retained_fasta.append(record)
            row_keep_offsets[record_id] = offset + 1
        else:
            unmatched.append(record_id)
    if fasta_path.exists():
        write_fasta(fasta_path, retained_fasta)
    result = FileResult(
        protein=path.parent.name,
        workbook=path.name,
        identity_otsu=identity_otsu,
        identity_threshold=identity_threshold,
        coverage_otsu=coverage_otsu,
        coverage_threshold=coverage_threshold,
        total=len(rows),
        retained=len(accepted_rows),
        removed=len(rows) - len(accepted_rows),
        fasta_total=len(fasta_records),
        fasta_retained=len(retained_fasta),
        unmatched_fasta_ids=unmatched,
    )
    return result, [tuple(cell.value for cell in sheet[1])], accepted_rows, retained_fasta


def build_mix(directory: Path, headers: list[tuple[object, ...]], rows: list[tuple[object, ...]], fasta: list[tuple[str, str]]) -> None:
    workbook = Workbook()
    sheet = workbook.active
    sheet.title = "BLAST Results"
    if headers:
        sheet.append(list(headers[0]))
    for row in rows:
        sheet.append(list(row))
    workbook.save(directory / "mix.xlsx")
    write_fasta(directory / "mix.fasta", fasta)


def run(stage1: Path, stage2: Path) -> list[FileResult]:
    stage2_exists = stage2.exists()
    if stage2_exists:
        if not stage2.is_dir():
            raise FileExistsError(f"destination is not a directory: {stage2}")
        if any(stage2.iterdir()):
            raise FileExistsError(f"destination is not empty: {stage2}")
    shutil.copytree(stage1, stage2, dirs_exist_ok=stage2_exists)
    results: list[FileResult] = []
    for protein_dir in sorted(path for path in stage2.iterdir() if path.is_dir()):
        mix_headers: list[tuple[object, ...]] = []
        mix_rows: list[tuple[object, ...]] = []
        mix_fasta: list[tuple[str, str]] = []
        for workbook_path in sorted(protein_dir.glob("*.xlsx")):
            if workbook_path.name.lower() == "mix.xlsx":
                continue
            result, headers, rows, fasta = process_workbook(workbook_path)
            results.append(result)
            if not mix_headers:
                mix_headers = headers
            elif headers != mix_headers:
                raise ValueError(f"{workbook_path}: columns differ from other species in {protein_dir.name}")
            mix_rows.extend(rows)
            mix_fasta.extend(fasta)
        if mix_headers:
            build_mix(protein_dir, mix_headers, mix_rows, mix_fasta)
    return results


def chinese_report(results: list[FileResult]) -> str:
    total_rows = sum(item.total for item in results)
    retained_rows = sum(item.retained for item in results)
    removed_rows = sum(item.removed for item in results)
    fasta_total = sum(item.fasta_total for item in results)
    fasta_retained = sum(item.fasta_retained for item in results)
    lines = [
        "PHgo BLAST 结果 Otsu 第一次筛选报告",
        "",
        f"总计：{len(results)} 个物种工作簿；Excel {total_rows} 条，保留 {retained_rows} 条，标红并剔除 {removed_rows} 条；",
        f"FASTA {fasta_total} 条，过滤后 {fasta_retained} 条。",
        "各蛋白 mix 汇总：",
    ]
    for protein in sorted({item.protein for item in results}):
        members = [item for item in results if item.protein == protein]
        lines.append(
            f"{protein}：Excel {sum(item.total for item in members)} 条，保留 {sum(item.retained for item in members)} 条，"
            f"剔除 {sum(item.removed for item in members)} 条；mix FASTA {sum(item.fasta_retained for item in members)} 条。"
        )
    lines.append("")
    for item in results:
        lines.append(f"[{item.protein} / {item.workbook}]")
        lines.append(
            f"Identity：Otsu={item.identity_otsu:.2f}%，上限修正后的界限={item.identity_threshold:.2f}%；"
            f"Align_len / Query_length：Otsu={item.coverage_otsu:.2f}%，上限修正后的界限={item.coverage_threshold:.2f}%。"
        )
        lines.append(f"Excel：共 {item.total} 条，保留 {item.retained} 条，浅红标记并从 FASTA 删除 {item.removed} 条。")
        lines.append(f"FASTA：原 {item.fasta_total} 条，保留 {item.fasta_retained} 条。")
        if item.unmatched_fasta_ids:
            lines.append("未能与 Excel ID 对应的 FASTA 记录（未保留）：" + "、".join(item.unmatched_fasta_ids))
        lines.append("")
    return "\n".join(lines).rstrip() + "\n"


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("stage1", type=Path)
    parser.add_argument("stage2", type=Path)
    parser.add_argument("--json-log", type=Path)
    args = parser.parse_args()
    results = run(args.stage1, args.stage2)
    (args.stage2 / "筛选日志.txt").write_text(chinese_report(results), encoding="utf-8")
    if args.json_log:
        args.json_log.write_text(json.dumps([asdict(item) for item in results], ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
