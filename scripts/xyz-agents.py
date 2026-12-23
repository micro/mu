"""Pin a reviewed XYZ checkout's portable definitions and license in Mu."""
import json
import subprocess
import sys
from pathlib import Path

root = Path(sys.argv[1]).resolve()
def git(*args):
    return subprocess.check_output(["git", "-C", str(root), *args], text=True)

rev = git("rev-parse", "HEAD").strip()
bundle = {"revision": rev, "license": git("show", rev + ":LICENSE")}
for kind in ("agent", "workflow"):
    paths = git("ls-tree", "-r", "--name-only", rev, kind + "s").splitlines()
    bundle[kind] = {p.split("/")[1]: git("show", rev + ":" + p)
                    for p in paths if p.count("/") == 2 and p.endswith("/" + kind.upper() + ".md")}
    assert bundle[kind]
target = Path(__file__).resolve().parents[1] / "agent" / "xyz.json"
target.write_text(json.dumps(bundle, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
