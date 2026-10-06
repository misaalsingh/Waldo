"""Shared result parser for Waldo's pipe-delimited query output."""

from __future__ import annotations


def parse_result(result: str) -> list[dict[str, str]]:
    """Parse Waldo's pipe-delimited result string into a list of row dicts.

    Expected format:
        col1 | col2 | col3
        -----+------+-----
        val1 | val2 | val3
        val4 | val5 | val6
        (2 rows)

    Returns:
        List of dicts mapping column names to string values.
        Empty list if there are no data rows.
    """
    lines = result.strip().split("\n")
    if len(lines) < 2:
        return []

    # Line 0: headers
    headers = [h.strip() for h in lines[0].split("|")]

    # Line 1: separator (skip)
    # Lines 2+: data rows (skip footer lines starting with '(' and empty lines)
    rows: list[dict[str, str]] = []
    for line in lines[2:]:
        stripped = line.strip()
        if not stripped or stripped.startswith("("):
            continue
        values = [v.strip() for v in line.split("|")]
        rows.append(dict(zip(headers, values)))

    return rows
