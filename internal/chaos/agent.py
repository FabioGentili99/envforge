"""envforge chaos agent: network faults inside a node's network namespace (ADR-0034).

Runs in a helper container started with `--network container:<node>` and NET_ADMIN,
so every iptables rule and socket here belongs to the node. Configured by environment
variables (set by envforge):

  CHAOS_KIND      latency | loss | partition | stress | cleanup
  CHAOS_TARGET    node name (for messages)
  CHAOS_DURATION  seconds; 0 = until stopped (envforge chaos heal)
  CHAOS_DELAY_MS, CHAOS_JITTER_MS, CHAOS_PORTS   latency
  CHAOS_LOSS      loss, 0..1
  CHAOS_PEERS, CHAOS_PEER_NAMES                  partition (IPs, names for messages)
  CHAOS_CPU, CHAOS_MEMORY_MB                     stress

latency: Docker Desktop's kernel has no netem, so latency is added by a transparent TCP
proxy. The node's listening ports are redirected (iptables REDIRECT) to a proxy that
delays every response by DELAY (+/- JITTER) and forwards to the real port on 127.0.0.1.
Existing connections are reset (conntrack -D) so that they reconnect through the proxy.
TCP only; a node's own outgoing connections are not delayed.

loss: drops a random share of the packets the node sends (iptables statistic match).

partition: drops every packet between the node and the peer IPs, in both directions.

stress: CPU workers and allocated memory. envforge starts this helper inside the node's
cgroup, so the load counts against the node's own limits (or, with --neighbor, outside it).

The fault is reverted after CHAOS_DURATION or on SIGTERM (docker stop), whichever comes
first. Every rule lives in an ENVFORGE_* chain, so `cleanup` can remove leftovers safely.
"""
import asyncio
import os
import random
import signal
import subprocess
import time

KIND = os.environ.get("CHAOS_KIND", "")
TARGET = os.environ.get("CHAOS_TARGET", "?")
DURATION = float(os.environ.get("CHAOS_DURATION", "0"))
PROXY_BASE = 41000  # proxy ports: PROXY_BASE + index of the redirected port

NAT_CHAIN = "ENVFORGE_LATENCY"
LOSS_CHAIN = "ENVFORGE_LOSS"
PARTITION_CHAIN = "ENVFORGE_PARTITION"


def log(msg):
    # The "envforge-chaos" prefix is what Grafana annotations and `envforge logs` look for.
    print(f"envforge-chaos {msg}", flush=True)


def run(*args, check=True):
    res = subprocess.run(args, capture_output=True, text=True)
    if check and res.returncode != 0:
        raise RuntimeError(f"{' '.join(args)}: {res.stderr.strip()}")
    return res


def listening_ports():
    """TCP ports the node listens on (excluding loopback-only and our proxy ports)."""
    out = run("ss", "-ltnH").stdout
    ports = set()
    for line in out.splitlines():
        local = line.split()[3]  # e.g. 0.0.0.0:9092, [::]:9092, 127.0.0.11:41231
        host, _, port = local.rpartition(":")
        if host.startswith("127.") or host == "[::1]":
            continue
        if int(port) < PROXY_BASE:
            ports.add(int(port))
    return sorted(ports)


# ---- latency ---------------------------------------------------------------

async def pipe(reader, writer, delay_ms, jitter_ms):
    """Copies reader to writer, holding each chunk back by the delay; order is kept."""
    queue = asyncio.Queue()

    async def send():
        while True:
            due, data = await queue.get()
            if data is None:
                break
            await asyncio.sleep(max(0.0, due - time.monotonic()))
            writer.write(data)
            await writer.drain()

    sender = asyncio.create_task(send())
    last_due = 0.0
    try:
        while data := await reader.read(65536):
            d = (delay_ms + random.uniform(-jitter_ms, jitter_ms)) / 1000 if delay_ms else 0
            last_due = max(last_due, time.monotonic() + max(0.0, d))  # never reorder bytes
            await queue.put((last_due, data))
    except (ConnectionError, OSError):
        pass
    finally:
        await queue.put((0, None))
        try:
            await sender
        except (ConnectionError, OSError):
            pass
        writer.close()


def proxy_handler(port, delay_ms, jitter_ms):
    async def handle(client_r, client_w):
        try:
            up_r, up_w = await asyncio.open_connection("127.0.0.1", port)
        except OSError:
            client_w.close()
            return
        await asyncio.gather(
            pipe(client_r, up_w, 0, 0),                 # requests: as fast as possible
            pipe(up_r, client_w, delay_ms, jitter_ms),  # responses: delayed
        )
    return handle


async def latency(stop):
    delay = int(os.environ.get("CHAOS_DELAY_MS", "0"))
    jitter = int(os.environ.get("CHAOS_JITTER_MS", "0"))
    ports = [int(p) for p in os.environ.get("CHAOS_PORTS", "").split(",") if p] or listening_ports()
    if not ports:
        raise RuntimeError("the node listens on no TCP port: nothing to delay (latency applies to responses)")

    servers = []
    for i, port in enumerate(ports):
        servers.append(await asyncio.start_server(proxy_handler(port, delay, jitter), "0.0.0.0", PROXY_BASE + i))
    run("iptables", "-t", "nat", "-N", NAT_CHAIN)
    run("iptables", "-t", "nat", "-A", "PREROUTING", "-j", NAT_CHAIN)
    for i, port in enumerate(ports):
        run("iptables", "-t", "nat", "-A", NAT_CHAIN, "-p", "tcp", "--dport", str(port),
            "-j", "REDIRECT", "--to-ports", str(PROXY_BASE + i))
    reset_connections(ports)
    spec = f"+{delay}ms" + (f" ±{jitter}ms" if jitter else "")
    log(f"injected latency {spec} on {TARGET} (ports {','.join(map(str, ports))}){until()}")
    try:
        await stop.wait()
    finally:
        cleanup_latency()
        for s in servers:
            s.close()
        reset_connections(ports)  # connections through the proxy reconnect directly
        log(f"reverted latency on {TARGET}")


def reset_connections(ports):
    """Forget the tracked connections to these ports: their next packet is NATed afresh,
    which resets them, and the clients reconnect (through the proxy, or directly)."""
    for port in ports:
        run("conntrack", "-D", "-p", "tcp", "--orig-port-dst", str(port), check=False)


def cleanup_latency():
    run("iptables", "-t", "nat", "-D", "PREROUTING", "-j", NAT_CHAIN, check=False)
    run("iptables", "-t", "nat", "-F", NAT_CHAIN, check=False)
    run("iptables", "-t", "nat", "-X", NAT_CHAIN, check=False)


# ---- loss ------------------------------------------------------------------

async def loss(stop):
    p = float(os.environ.get("CHAOS_LOSS", "0"))
    if not 0 < p <= 1:
        raise RuntimeError(f"loss must be between 0 and 1, got {p}")
    run("iptables", "-N", LOSS_CHAIN)
    run("iptables", "-A", "OUTPUT", "-j", LOSS_CHAIN)
    run("iptables", "-A", LOSS_CHAIN, "!", "-o", "lo", "-m", "statistic", "--mode", "random",
        "--probability", f"{p:.4f}", "-j", "DROP")
    log(f"injected loss {p * 100:g}% on {TARGET}{until()}")
    try:
        await stop.wait()
    finally:
        cleanup_loss()
        log(f"reverted loss on {TARGET}")


def cleanup_loss():
    run("iptables", "-D", "OUTPUT", "-j", LOSS_CHAIN, check=False)
    run("iptables", "-F", LOSS_CHAIN, check=False)
    run("iptables", "-X", LOSS_CHAIN, check=False)


# ---- partition -------------------------------------------------------------

async def partition(stop):
    peers = [p for p in os.environ.get("CHAOS_PEERS", "").split(",") if p]
    if not peers:
        raise RuntimeError("no peers to cut off")
    run("iptables", "-N", PARTITION_CHAIN)
    run("iptables", "-I", "INPUT", "-j", PARTITION_CHAIN)
    run("iptables", "-I", "OUTPUT", "-j", PARTITION_CHAIN)
    for ip in peers:  # both directions: what the peers send and what the node sends them
        run("iptables", "-A", PARTITION_CHAIN, "-s", ip, "-j", "DROP")
        run("iptables", "-A", PARTITION_CHAIN, "-d", ip, "-j", "DROP")
    log(f"injected partition on {TARGET} from {os.environ.get('CHAOS_PEER_NAMES', ','.join(peers))}{until()}")
    try:
        await stop.wait()
    finally:
        cleanup_partition()
        log(f"reverted partition on {TARGET}")


def cleanup_partition():
    run("iptables", "-D", "INPUT", "-j", PARTITION_CHAIN, check=False)
    run("iptables", "-D", "OUTPUT", "-j", PARTITION_CHAIN, check=False)
    run("iptables", "-F", PARTITION_CHAIN, check=False)
    run("iptables", "-X", PARTITION_CHAIN, check=False)


# ---- stress ----------------------------------------------------------------

def burn():
    """A CPU worker: spins until terminated."""
    signal.signal(signal.SIGTERM, signal.SIG_DFL)
    while True:
        pass


async def stress(stop):
    """CPU workers and/or memory that is allocated and touched. Run inside the node's
    cgroup (--cgroup-parent), they count against the node's own cpus and memory limits."""
    import multiprocessing

    workers = int(os.environ.get("CHAOS_CPU", "0"))
    mem_mb = int(os.environ.get("CHAOS_MEMORY_MB", "0"))
    if workers <= 0 and mem_mb <= 0:
        raise RuntimeError("nothing to stress: set cpu workers and/or memory")
    procs = [multiprocessing.Process(target=burn, daemon=True) for _ in range(workers)]
    for p in procs:
        p.start()
    hog = []
    for _ in range(mem_mb):
        block = bytearray(1 << 20)
        for i in range(0, len(block), 4096):  # touch every page, so it is really resident
            block[i] = 1
        hog.append(block)
    parts = ([f"{workers} cpu worker(s)"] if workers else []) + ([f"{mem_mb}MiB memory"] if mem_mb else [])
    log(f"injected stress {' + '.join(parts)} on {TARGET}{until()}")
    try:
        await stop.wait()
    finally:
        for p in procs:
            p.terminate()
        hog.clear()
        log(f"reverted stress on {TARGET}")


# ---- main ------------------------------------------------------------------

def until():
    return f" for {DURATION:g}s" if DURATION else " until healed"


async def main():
    if KIND == "cleanup":
        cleanup_latency()
        cleanup_loss()
        cleanup_partition()
        log(f"cleaned up network faults on {TARGET}")
        return
    stop = asyncio.Event()
    loop = asyncio.get_running_loop()
    for sig in (signal.SIGTERM, signal.SIGINT):
        loop.add_signal_handler(sig, stop.set)
    if DURATION:
        loop.call_later(DURATION, stop.set)
    faults = {"latency": latency, "loss": loss, "partition": partition, "stress": stress}
    if KIND not in faults:
        raise RuntimeError(f"unknown CHAOS_KIND {KIND!r}")
    await faults[KIND](stop)


if __name__ == "__main__":
    try:
        asyncio.run(main())
    except RuntimeError as e:
        {"latency": cleanup_latency, "loss": cleanup_loss, "partition": cleanup_partition}.get(KIND, lambda: None)()
        log(f"failed: {e}")
        raise SystemExit(1)
