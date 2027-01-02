"""Score deterministic workspace contracts. No live model calls or schedules."""
import json
import os
from pathlib import Path
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
CASES = {
    "Connected tool round trip": "agent.TestConnectionRoundTrip",
    "Dispatch permissions": "agent.TestNativeScopeEnforcedAtDispatch",
    "Private principal isolation": "agent.TestPublicToolPrincipalCleared",
    "Conversation continuity": "internal/thread.TestRootIsAccountScopedStableAndIndependent",
    "Source isolation": "internal/thread.TestCachedContentIsLocalDurableAndScoped",
    "Interrupted work": "agent/exec.TestWorkReceiptPreventsToolReplay",
    "Single delivery": "agent/exec.TestPreparedResultHeldAndDeliveredOnce",
    "Brief recovery": "agent/exec.TestBriefRecovery",
    "App data retention": "service/apps.TestCatalogUpdatePreservesIdentityAndData",
    "Local edits preserved": "service/apps.TestAutomaticUpdatesRequireOptInAndUnchangedCode",
}


def main():
    packages = sorted({"./" + case.split(".")[0] for case in CASES.values()})
    pattern = "^(" + "|".join(case.split(".")[1] for case in CASES.values()) + ")$"
    env = dict(os.environ)
    env.setdefault("GOMAXPROCS", "1")
    command = ["go", "test", "-p", "1", "-json", "-count=1", "-run", pattern, *packages]
    results = {}
    with subprocess.Popen(command, cwd=ROOT, env=env, stdout=subprocess.PIPE, text=True) as proc:
        for line in proc.stdout:
            event = json.loads(line)
            if event.get("Action") in ("pass", "fail", "skip") and "Test" in event:
                key = event["Package"].removeprefix("mu/") + "." + event["Test"]
                results[key] = event
    passed = 0
    for label, key in CASES.items():
        event = results.get(key, {})
        status = event.get("Action", "blocked")
        passed += status == "pass"
        print(f"{status:7} {label:30} {event.get('Elapsed', 0):.3f}s  {key}")
    print(f"{passed}/{len(CASES)} workspace checks passed")
    return int(proc.returncode != 0 or passed != len(CASES))


if __name__ == "__main__":
    sys.exit(main())
