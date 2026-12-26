"""Compare synthetic observations with the bounded-input v1 examples."""

import json
import re
import sys
from pathlib import Path

CONTRACT = Path(__file__).resolve().parents[1] / "contracts/bounded-input-v1.json"
SIZES = {"empty": 0, "below": 3, "exact": 4, "overflow": 5}


def unique_object(pairs):
    fields = {}
    for key, value in pairs:
        if key in fields:
            raise ValueError("duplicate key")
        fields[key] = value
    return fields


def load(path):
    document = json.loads(path.read_text(encoding="utf-8"), object_pairs_hook=unique_object)
    if not isinstance(document, dict) or document.get("version") != "bounded-input/v1":
        raise ValueError("unsupported version")
    cases = document.get("cases")
    if not isinstance(cases, dict) or cases.keys() != SIZES.keys():
        raise ValueError("expected exactly the v1 cases")
    return document


def load_contract():
    contract = load(CONTRACT)
    if (
        contract.keys() != {"version", "limit", "cases"}
        or type(contract["limit"]) is not int
        or contract["limit"] != 4
    ):
        raise ValueError("invalid fixture header")
    for name, size in SIZES.items():
        case = contract["cases"][name]
        if not isinstance(case, dict) or case.keys() != {"input_hex", "expected"}:
            raise ValueError(f"invalid fixture fields for {name}")
        data = case["input_hex"]
        if (
            not isinstance(data, str)
            or len(data) != 2 * size
            or not re.fullmatch("[0-9a-f]*", data)
        ):
            raise ValueError(f"invalid fixture input for {name}")
        expected = case["expected"]
        if name == "overflow":
            if expected != {"status": "too_large"}:
                raise ValueError("invalid fixture refusal")
        elif expected != {"status": "ok", "payload_hex": data}:
            raise ValueError(f"invalid fixture result for {name}")
    return contract


def compare(path):
    contract = load_contract()
    observed = load(path)
    if observed.keys() != {"version", "cases"}:
        raise ValueError("unexpected fields")
    for name, case in contract["cases"].items():
        if observed["cases"][name] != case["expected"]:
            raise ValueError(f"{name}: result differs")
    print(f"{contract['version']}: {len(contract['cases'])} cases matched")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit("usage: compare.py OBSERVATIONS.json")
    try:
        compare(Path(sys.argv[1]))
    except (OSError, ValueError) as error:
        sys.exit(f"comparison failed: {error}")
