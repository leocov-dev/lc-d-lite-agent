"""Spike 6 atomic config write: temp file, fsync, rename, fsync dir.
Usage: atomic.py <dir> [count]. Verifies each write and reports timings."""
import json
import os
import statistics
import sys
import time

d = sys.argv[1]
n = int(sys.argv[2]) if len(sys.argv) > 2 else 200
os.makedirs(d, exist_ok=True)
target = os.path.join(d, "device.json")
times = []
for i in range(n):
    doc = {"seq": i, "device_uuid": "a3c52f5e-8d71-4c4b-a901-2e3c6a7f8901", "pad": "x" * 512}
    t0 = time.perf_counter()
    tmp = target + ".tmp"
    with open(tmp, "w") as f:
        json.dump(doc, f)
        f.flush()
        os.fsync(f.fileno())
    os.rename(tmp, target)
    dfd = os.open(d, os.O_RDONLY)
    os.fsync(dfd)
    os.close(dfd)
    times.append((time.perf_counter() - t0) * 1000)
    with open(target) as f:
        assert json.load(f)["seq"] == i
ms = sorted(times)
print(f"{n} atomic writes OK | ms min {ms[0]:.1f} median {statistics.median(ms):.1f} "
      f"p95 {ms[int(n * 0.95) - 1]:.1f} max {ms[-1]:.1f}")
