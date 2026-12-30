"""Run python3 scripts/index-apps.py ../xyz after reviewing XYZ definitions."""
import json
import pathlib
import sys

root = pathlib.Path(sys.argv[1])
index = {}
for path in sorted((root / "definitions/apps").glob("*/APP.md")):
    fields = {}
    for section in path.read_text(encoding="utf8").split("\n## ")[1:]:
        heading, _, content = section.partition("\n")
        fields[heading] = content.strip()
    if not all(fields.get(key) for key in ("Inputs", "Outputs", "Intent")):
        raise ValueError(f"Incomplete discovery fields in {path}")
    index[path.parent.name] = " | ".join(fields[k] for k in ("Inputs", "Outputs", "Intent"))
if not index:
    raise ValueError("No definitions found")
pathlib.Path("service/apps/intents.json").write_text(json.dumps(index, ensure_ascii=False, indent=2)+"\n", encoding="utf8")
