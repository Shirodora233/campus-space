#!/usr/bin/env python3
"""
Lightweight concurrent load generator to trigger K3s HPA auto-scaling on core-svc
and record QPS, latency percentiles, and Pod load-balancing distribution.
"""
import argparse
import collections
import concurrent.futures
import json
import statistics
import time
import urllib.request


def fire(url: str):
    t0 = time.perf_counter()
    try:
        with urllib.request.urlopen(url, timeout=8) as resp:
            pod = resp.headers.get("X-Pod-Name", "unknown")
            body = resp.read()
            ms = (time.perf_counter() - t0) * 1000.0
            cache = ""
            try:
                cache = json.loads(body).get("cache", "")
            except Exception:
                pass
            return resp.status, ms, pod, cache
    except Exception:
        ms = (time.perf_counter() - t0) * 1000.0
        return 0, ms, "error", ""


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--base", default="http://8.163.119.43")
    parser.add_argument("--mode", choices=["spaces", "stress"], default="stress")
    parser.add_argument("--workers", type=int, default=20)
    parser.add_argument("--duration", type=int, default=75)
    parser.add_argument("--rounds", type=int, default=45000)
    args = parser.parse_args()

    url = (
        f"{args.base}/api/core/spaces"
        if args.mode == "spaces"
        else f"{args.base}/api/core/stress?rounds={args.rounds}"
    )
    print(f"Target: {url} | workers={args.workers} | duration={args.duration}s")

    end_at = time.time() + args.duration
    latencies = []
    pods = collections.Counter()
    caches = collections.Counter()
    ok = 0
    err = 0

    def worker():
        nonlocal ok, err
        local_lat = []
        local_pods = collections.Counter()
        local_caches = collections.Counter()
        local_ok = 0
        local_err = 0
        while time.time() < end_at:
            status, ms, pod, cache = fire(url)
            if status == 200:
                local_ok += 1
                local_lat.append(ms)
                local_pods[pod] += 1
                if cache:
                    local_caches[cache] += 1
            else:
                local_err += 1
        return local_ok, local_err, local_lat, local_pods, local_caches

    t_start = time.time()
    with concurrent.futures.ThreadPoolExecutor(max_workers=args.workers) as pool:
        futs = [pool.submit(worker) for _ in range(args.workers)]
        for f in futs:
            lok, lerr, llat, lpods, lcaches = f.result()
            ok += lok
            err += lerr
            latencies.extend(llat)
            pods.update(lpods)
            caches.update(lcaches)

    elapsed = time.time() - t_start
    latencies.sort()
    p50 = latencies[int(len(latencies) * 0.50)] if latencies else 0
    p95 = latencies[int(len(latencies) * 0.95)] if latencies else 0
    p99 = latencies[int(len(latencies) * 0.99)] if latencies else 0

    print("\n=== Load Test Summary ===")
    print(f"Duration: {elapsed:.1f}s | Success: {ok} | Errors: {err} | QPS: {ok / elapsed:.1f} req/s")
    if latencies:
        print(f"Latency: avg={statistics.mean(latencies):.1f}ms | p50={p50:.1f}ms | p95={p95:.1f}ms | p99={p99:.1f}ms")
    if caches:
        print(f"Redis Cache: {dict(caches)}")
    print("Pod Distribution:")
    for pod, cnt in pods.most_common():
        print(f"  - {pod}: {cnt} ({cnt * 100.0 / max(ok, 1):.1f}%)")


if __name__ == "__main__":
    main()
