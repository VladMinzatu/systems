# Backlog

---

## Track A: eBPF through applications (ebpf-go)

| # | Project | What you build | Prog / map types exercised | OS fundamental angle |
|---|---|---|---|---|
| A1 | **execsnoop/opensnoop, two ways** | Process and file-open tracer; emit via both perf buffer and ringbuf, load-test both and count dropped events | `tracepoint`, `raw_tp`; `RINGBUF` vs `PERF_EVENT_ARRAY` | Ringbuf reserve/commit design, per-CPU vs shared buffers, ordering |
| A2 | **Syscall latency histograms** | biolatency/funclatency-style log2 histograms per syscall and per cgroup | `fentry`/`fexit` vs `kprobe`/`kretprobe` (measure the overhead difference); `PERCPU_ARRAY`, `HASH` | Per-CPU data to avoid contention, log-bucketed histograms |
| A3 | **Sampling CPU + off-CPU profiler → pprof** | On-CPU sampling plus off-CPU time from `sched_switch`, output as `.pb.gz` | `perf_event`, `tp_btf/sched_switch`; `STACK_TRACE`, `LRU_HASH` | Stack unwinding (frame pointers), ELF symbolization, scheduler states |
| A4 | **Go runtime X-ray** | Trace goroutine create/park/ready and GC phases in an unmodified Go binary | `uprobe` (and why `uretprobe` breaks with Go stack growth); `uprobe.multi` | Go's G/M/P model, reading runtime structs via DWARF offsets |
| A5 | **TLS plaintext sniffer** | Hook `SSL_read`/`SSL_write` in libssl to see HTTPS plaintext from curl/Python | `uprobe`/`uretprobe`; `HASH` keyed on tid to stitch entry and exit | Userspace ABI, calling conventions, shared-library symbol resolution |
| A6 | **XDP firewall + L4 load balancer** | CIDR blocklist, then a Maglev-hashed LB with conntrack | `XDP`; `LPM_TRIE`, `LRU_HASH`, `DEVMAP`, `bpf_redirect_map` | Packet parsing under verifier bounds, consistent hashing, connection tracking |
| A7 | **AF_XDP userspace packet echo/forwarder** | Kernel-bypass packet I/O in Go | `XDP` + `XSKMAP` | UMEM plus fill/completion/RX/TX rings: the textbook shared-memory SPSC ring with memory barriers (next step after the SPSC ringbuf) |
| A8 | **Sockmap TCP proxy** | Proxy that splices sockets in-kernel, benchmarked against a userspace proxy and `splice(2)` | `sk_msg`, `sk_skb`, `sockops`; `SOCKHASH` | Socket layer, zero-copy, the cost of a byte per syscall |
| A9 | **Per-cgroup network policy** | "Container X may only connect to Y", plus transparent connect redirect | `cgroup_skb`, `cgroup/connect4`, `sk_lookup`; `SK_STORAGE`, `CGROUP_STORAGE` | cgroups v2 hierarchy, local storage attached to kernel objects |
| A10 | **Tail-call protocol pipeline: DNS logger** | TC program parses Ethernet → IP → UDP → DNS, dispatching each layer via tail calls | `tcx`/`TC`; `PROG_ARRAY`, `BLOOM_FILTER` (seen-domain dedup) | Layered parsing within verifier instruction and loop limits |
| A11 | **Mini-Tetragon (LSM enforcement)** | Deny exec of binaries outside an allowlist, block writes to protected paths | `lsm`; `TASK_STORAGE`, `INODE_STORAGE` | Security hooks, observing vs enforcing |
| A12 | **Kernel-side token-bucket rate limiter** | Per-source-IP rate limit with periodic refill | `TC`/`XDP`; `bpf_timer`, `PERCPU_HASH`, `bpf_spin_lock` in map values | Token bucket, locking inside the kernel, timers |
| A13 | **Custom `ps`/`lsof` via BPF iterators** | Walk tasks and their open files without parsing `/proc` | `iter/task`, `iter/task_file`; pinned iterators in bpffs | Kernel object graphs; compare with the cost of text parsing in `/proc` |
| A14 | **Toy sched_ext scheduler** | FIFO, then weighted-vtime, then "latency-critical cgroup first". Check ebpf-go struct_ops maturity first; libbpf skeleton is the fallback | `struct_ops` (sched_ext) | Run queues, dispatch queues, fairness, CFS/EEVDF concepts |
| A15 | **TCP congestion control in BPF** | Reno, then something like BBR-lite | `struct_ops` (`tcp_congestion_ops`) | Control loops, AIMD; ties into backpressure work |
| A16 | **Kernel↔user control plane** | Push config/commands from Go into BPF without map polling; stretch: a data structure living in a BPF arena | `USER_RINGBUF`, `QUEUE`/`STACK` maps, `ARENA` (6.9+) | Shared-memory allocators, bidirectional rings |
| A17 | **BPF-native data structures** | A priority queue and an LRU list that live inside BPF, built with `bpf_obj_new`, `bpf_rbtree_add` and `bpf_list_push_back`, iterated with `bpf_for`/`bpf_loop`; plug the rbtree into A14 as the vtime queue | kfuncs, kptrs, open-coded iterators, `bpf_spin_lock` | Verifier-checked ownership: who frees a node, and how the verifier proves it |
| A18 | **Container device + sysctl policy** | Add "no `/dev/mem`, no raw block devices, read-only `net.*` sysctls" to the C3 runtime. Closes the coverage gaps listed at the bottom | `cgroup/dev`, `cgroup/sysctl`; `flow_dissector` as a stretch (custom encapsulation header) | Device cgroup semantics in v2 (v1 had a file API, v2 has only BPF) |

---

## Track T: Tracing, end to end (kprobe · fentry · uprobe · USDT · perf)

Track A uses tracing as a means to an end. This track is about the mechanisms themselves: how each probe type is implemented, what it can see, what it costs and how it fails. It then puts them together in complete tools.

### T.0 Attach-point cheat sheet (fill in your measured numbers from T1)

| Attach type | How it works | How you get arguments | Can attach to | Gotchas |
|---|---|---|---|---|
| `kprobe` | `int3` breakpoint, or an ftrace call site when the probe is at function entry (`KPROBES_ON_FTRACE`) | `pt_regs` + `PT_REGS_PARMn`; every dereference needs `bpf_probe_read_kernel` (CO-RE helps) | Almost any kernel instruction, including offsets inside a function | Inlined/static functions disappear or get renamed (`.isra.0`, `.constprop.0`); see `/sys/kernel/debug/kprobes/blacklist` |
| `kretprobe` | Replaces the return address with a trampoline | Return value only; stash the entry args in a `HASH` keyed by tid | Function returns | `maxactive` runs out under deep concurrency or recursion, so events are silently missed |
| `kprobe.multi` (~5.18) | fprobe (ftrace-based); one link for thousands of functions | `pt_regs` + `bpf_get_func_ip` + attach cookie | Function entries | Attach/detach is fast, which is why bpftrace and retsnoop use it |
| `kprobe.session` (~6.10) | One program runs at both entry and exit | `bpf_session_is_return`, `bpf_session_cookie` | Function entry + exit | Replaces the "stash args in a hash" pattern |
| `fentry` / `fexit` | BPF trampoline: the ftrace nop is patched into a direct call | Typed BTF args that you dereference directly; `fexit` sees the args *and* the return value | Functions with BTF that aren't `notrace`; also other BPF programs | One trampoline per function, so attaching to thousands is slow |
| `fmod_ret` | Trampoline that can replace the return value | Same as fentry | `ALLOW_ERROR_INJECTION` functions, LSM hooks | Gives you fault injection (V2) |
| `tracepoint` | Static call sites with a stable format | Struct described in `/sys/kernel/tracing/events/*/*/format` | Only where kernel devs put one | Stable across kernels but limited in what it exposes |
| `raw_tp` / `tp_btf` | Same call sites without argument marshalling; `tp_btf` gets BTF types | Raw tracepoint args (typed with `tp_btf`) | Tracepoints | Usually the cheapest kernel attach point |
| `uprobe` | `int3` written into a per-mm COW copy of the text page; out-of-line single-step via the `[uprobes]` XOL mapping | User `pt_regs`, `bpf_probe_read_user` | Any instruction in an ELF file, by **file offset** | Fires in *every* process that maps the inode, so filter by pid; each hit is a trap (~µs) |
| `uretprobe` | Overwrites the user return address | Return register | Function returns | Breaks Go (stacks get copied), `longjmp` and C++ exceptions; newer x86 kernels speed it up with a `uretprobe` syscall |
| `uprobe.multi` (~6.6) / `uprobe.session` | Many uprobes behind one link | Same as uprobe + cookie | Many offsets in one binary | ebpf-go: `link.UprobeMulti` |
| USDT | A `nop` plus a `.note.stapsdt` ELF note; underneath it's a uprobe on the nop | Arg-spec strings such as `-4@%edx` or `8@-16(%rbp)` that you have to interpret | Probes the developer compiled in | Semaphores (`ref_ctr_offset`) gate expensive arguments; **ebpf-go has no USDT support**, so you build it (U4) |
| `perf_event` | PMU overflow interrupt (an NMI on x86) or hrtimer | `bpf_perf_event_data`: regs, `sample_period`, `addr` | Per-CPU or per-task events | NMI context restricts which helpers you can call |

### T: Kernel probe mechanics

| # | Project | What you build | Mechanisms | Fundamental angle |
|---|---|---|---|---|
| T1 | **Probe overhead bench** | A tight `getppid()` loop; for each attach type (tracepoint, raw_tp, tp_btf, kprobe at entry, kprobe at `+offset` to force `int3`, kretprobe, fentry, fexit, kprobe.multi, kprobe.session) record ns/op and `run_time_ns` (via `kernel.bpf_stats_enabled`). Fills in T.0 | All kernel attach types | Trap vs ftrace vs trampoline; what IBT/retpolines/mitigations add |
| T2 | **What can each probe see?** | Hook `do_sys_openat2`, `tcp_sendmsg` and a small static helper with every mechanism. Read `struct filename` through BTF (fentry) and through `bpf_probe_read_kernel` + CO-RE (kprobe). Try an inlined function and an `.isra` clone, then write a small "can I probe X?" checker using `available_filter_functions` + BTF | kprobe, fentry, CO-RE, BTF | How compiler optimizations limit observability; CO-RE relocations |
| T3 | **Missed-events forensics** | Force each kind of loss on purpose: kretprobe `maxactive` exhaustion, recursion (probing a function your own program's helpers call), full rings, NMI reentrancy. Then surface it via `bpf_prog_info.recursion_misses`, the link's missed counts, and the ring's drop counters | kretprobe, ringbuf, prog stats | A tracer that doesn't count its own drops can't be trusted |
| T4 | **Mass-attach race** | Attach to every `vfs_*` + `tcp_*` function three ways (N kprobes, one kprobe.multi, N fentry links); time attach/detach and watch `text_poke` during it | kprobe.multi, fentry, ftrace | Live kernel code patching, `stop_machine`, why batching matters |
| T5 | **function_graph clone** | Per-tid depth stack on fentry/fexit or kprobe.session over a function set; print an indented call tree with durations for a single `write()` on ext4 or a single `connect()` | kprobe.session, `bpf_get_func_ip`, cookies | Reading kernel control flow; how ftrace's own function_graph works |
| T6 | **Tracing BPF with BPF** | fentry/fexit on A6's XDP program to get per-packet latency; `freplace` to hot-swap one subprogram of a running XDP program | `fentry` on BPF progs, `BPF_PROG_TYPE_EXT` | Trampolines attached to JITed BPF; program extension; what `bpftool prog profile` does |

### U: Userspace probes (uprobes + USDT)

| # | Project | What you build | Mechanisms | Fundamental angle |
|---|---|---|---|---|
| U1 | **Uprobe anatomy, three ways** | Attach the same probe via tracefs `uprobe_events`, raw `perf_event_open` with the `uprobe` PMU (`/sys/bus/event_source/devices/uprobe/type`), and ebpf-go. Compute the file offset from the symbol yourself (`st_value - p_vaddr + p_offset`). Watch the `0xCC` show up in `/proc/pid/mem` (not on disk) and the `[uprobes]` mapping appear in `/proc/pid/maps` | uprobe, perf PMU | COW text pages, the cost of trap + single-step, PIE vs non-PIE |
| U2 | **Go-safe uprobes** | Show the `uretprobe` crash when a Go stack grows, then fix it by disassembling the function (`golang.org/x/arch/x86/x86asm`) and putting a uprobe on every `RET`. Decode Go strings, slices and interfaces from regabi registers; get the goroutine id from `runtime.g` (in `r14` on amd64) | uprobe, `uprobe.multi` | Go ABIInternal, stack copying, why tid ≠ goroutine (feeds V9 and A4) |
| U3 | **`ltrace -c` clone** | One `uprobe.multi` link on every exported symbol in libc (cookie = symbol index); per-function call counts and latency for any command | `uprobe.multi`/`uprobe.session`, cookies | Dynamic linking, PLT/GOT, symbol versions (`memcpy@GLIBC_2.14`) |
| U4 | **Write a USDT library for ebpf-go** | Parse `.note.stapsdt` (provider, name, pc, base, semaphore, arg spec) and apply the `.stapsdt.base` adjustment. Arm semaphores through `ref_ctr_offset` (`link.UprobeOptions.RefCtrOffset`). Compile arg specs into a spec map read by a BPF-side `usdt_arg(ctx, n)` (modelled on libbpf's `usdt.bpf.h`). Test on Python, Node, Postgres and glibc's own `libc:*` probes (`readelf -n`) | USDT, uprobe, `ref_ctr_offset` | ELF notes, x86 operand encoding, is-enabled semaphores |
| U5 | **Putting USDT in your own code** | C with `<sys/sdt.h>`; then compare the Go options: cgo + `sdt.h`, runtime-generated probes (libstapsdt/`salp`), and a `//go:noinline` empty function used as a "poor man's USDT". Measure the cost of a *disabled* probe for each | USDT, uprobe | The zero-cost-when-off contract, and what breaks it |

### P: The perf subsystem (with and without BPF)

| # | Project | What you build | perf / BPF surface | Fundamental angle |
|---|---|---|---|---|
| P1 | **`perf stat` from scratch** | `perf_event_open` from Go (`x/sys/unix`): event groups (`PERF_FORMAT_GROUP`), multiplexing and `time_enabled/time_running` scaling, `inherit`, per-cgroup counting. Measure IPC, LLC misses and branch-misses for B1/B3/go-heap benchmarks and diff against real `perf stat` | HW/SW counters, groups | PMU counter scarcity, multiplexing error |
| P2 | **`rdpmc` self-profiler** | mmap the event's `perf_event_mmap_page`, read counters from userspace through its seqlock (`lock`, `index`, `offset`, `pmc_width`) with a tiny Go asm `RDPMC` stub; measure the cycles of a single function call | User-mode counter access (`/sys/bus/event_source/devices/cpu/rdpmc`) | A real seqlock in the wild (ties to B10); the cost of a syscall vs one instruction |
| P3 | **perf ring buffer by hand** | Sampling mode without BPF: data pages, `data_head` (acquire) / `data_tail` (release), parse `PERF_RECORD_SAMPLE/MMAP2/COMM/LOST`, handle records that wrap. Then overwrite/backward mode as a flight recorder | perf mmap ring | It's the same ring `PERF_EVENT_ARRAY` writes into, which explains A1's results; compare with B11 |
| P4 | **How BPF attaches, from below** | `strace` your own ebpf-go loader: the legacy path (tracefs/PMU + `perf_event_open` + `PERF_EVENT_IOC_SET_BPF`) vs `BPF_LINK_CREATE`. kprobe/uprobe/tracepoint as perf PMUs; attach to SW events (`page-faults` with `PERF_SAMPLE_ADDR`, `context-switches`) and use a BPF program as a sample filter (return 0 to drop) | `perf_event` prog type, `bpf_perf_prog_read_value` | perf as BPF's original attachment layer |
| P5 | **Branch records** | `PERF_SAMPLE_BRANCH_STACK` sampling ("which path led here"), then `bpf_get_branch_snapshot` from fexit to capture the last ~32 branches when a function returns an error (Intel LBR; ARM BRBE is newer) | LBR, fexit | Hardware tracing on a budget; feeds V1 |
| P6 | **Hardware watchpoints** | `PERF_TYPE_BREAKPOINT` / `HW_BREAKPOINT_W` on one address in another process; BPF on the event grabs the writer's stack. Productized as V6 | Debug registers through perf | The 4 debug registers on x86, per-thread inheritance |
| P7 | **Data-address sampling** | PEBS `mem-loads`/`mem-stores` (or AMD IBS) with `PERF_SAMPLE_ADDR \| DATA_SRC \| WEIGHT`; decode `data_src` into L1/LLC/remote-DRAM hits. Productized as V7 | Precise sampling (`precise_ip`) | Memory hierarchy, skid, why precise events exist |

### V: Vertical apps (complete programs that combine the above)

| # | App | What it does | Built from | Why it's fun / what it teaches |
|---|---|---|---|---|
| V1 | **errno-hunter: "why did that syscall fail?"** | `errno-hunter -- mount ...` prints the deepest kernel call chain that produced `-EINVAL`, plus the LBR snapshot on Intel (in the style of retsnoop) | kprobe.multi/session over a subsystem, per-tid call stacks, P5 | Turns kernel source spelunking into a single command |
| V2 | **chaos-bpf: targeted fault injector** | `chaos --cgroup X --fn vfs_fsync --errno EIO --prob 0.01`; also fails allocations through `should_failslab`. Use it to break B8's WAL and go-fileio and check that recovery holds | `fmod_ret`, `bpf_override_return`, `/sys/kernel/debug/fail_function/injectable` | fsync error semantics ("fsyncgate"); testing what's hard to reproduce |
| V3 | **memleak for any process** | Outstanding allocations keyed by address with user stack ids and age; top unfreed stacks every N s. Then add sampling (1 in N) when full tracing gets too expensive | uprobes on `malloc/calloc/realloc/free/mmap/munmap`, glibc `memory_*` USDT, `STACK_TRACE` | Allocator behavior (B4), uprobe cost at high call rates |
| V4 | **DB query X-ray** | For each Postgres query: latency, off-CPU time, block I/O, buffer hits/misses, lock waits, cycles/instructions. SQLite variant via uprobes on `sqlite3_prepare_v2/step/finalize`. Output is the slowest queries with a "where did the time go" breakdown | Postgres USDT (`query__start/done`, `lock__wait__*`, `buffer__read__done`; requires a `--enable-dtrace` build in Docker), sched_switch, block tracepoints, P4-style counters | Kernel + user + PMU data in one view; the most "real product" app on this list |
| V5 | **Python profiler without touching the interpreter** | Mode 1: exact call graph from USDT `function__entry/return` (`--with-dtrace` build). Mode 2: perf-sampling plus a BPF frame walker over `_PyInterpreterFrame`, with offsets from `_Py_DebugOffsets` (3.13+). Output as pprof; compare with `python -X perf` | USDT (U4), `perf_event`, `bpf_probe_read_user` | Interpreter internals; reading another process's memory safely |
| V6 | **"Who wrote this?"** | `whowrote --pid P --sym main.counter` resolves the address through DWARF (C9), arms a per-thread HW write watchpoint, and logs every writer's stack and new value. Demo on a racy Go global | P6, C9 | A data breakpoint that works across processes |
| V7 | **False-sharing detector** | Group P7 samples by 64-byte cache line × CPU × access type; flag lines with cross-CPU writes. Run it on a Go program with adjacent atomic counters, then add padding and watch it disappear | P7, symbolization | A `perf c2c` clone; cache coherence made visible |
| V8 | **Black-box coverage** | Put a `uprobe.multi` on every function symbol of a binary you didn't build (e.g. `jq`); record first hits in a bitmap; report which functions a given input exercised | `uprobe.multi`, cookies, C9 | uprobe cost at scale; coverage without recompiling (cf. AFL QEMU mode) |
| V9 | **Zero-code Go HTTP tracing** | Read method and path from `*http.Request` at `serverHandler.ServeHTTP`, then join with kernel events (`tcp_sendmsg`, run-queue latency) using goroutine ids. Track G↔M mapping via `runtime.execute`/`gopark`. Emit OpenTelemetry spans | U2, DWARF offsets, tp_btf | Why runtimes break naive tid correlation (the core problem Beyla/Odigos solve) |
| V10 | **Lock-contention profiler** | Wait time and hold time per lock address with stacks for pthread mutexes (uprobes + `sys_enter_futex` for the slow path) and Go `sync.(*Mutex).lockSlow`/`runtime.semacquire1`. Cross-check against B3's numbers | uprobe, tracepoint, `STACK_TRACE` | The contended vs uncontended paths of futexes |
| V11 | **Working-set heatmap TUI** | Page faults with addresses mapped onto `/proc/pid/maps` regions and drawn as a live heatmap (reuse `tui-test`). Watch the Go GC, an mmap'd file scan and THP on vs off. Export traces for B16 | `exceptions:page_fault_user`, SW `page-faults` + `PERF_SAMPLE_ADDR` | Virtual memory as something you can watch |
| V12 | **"iotop that tells the truth"** | Pin page dirtying (`folio_account_dirtied`-ish; the name changes across kernels) on the process that did it, follow it through writeback to the block request, and show "dirtied by you, written by kworker" | fentry, block tracepoints, `TASK_STORAGE` | Page-cache writeback; why naive I/O attribution is wrong |
| V13 | **OOM black box** | A B11-style flight recorder of allocator/reclaim activity (`vmscan:*`, `compaction:*`, PSI) that dumps the 30 s before an `oom_kill_process` fentry fires | fentry, tracepoints, ringbuf | Memory reclaim and why the box was slow *before* it OOMed |
| V14 | **Live function `top`** | Type a glob (`vfs_*`, `libc:str*`, `main.*`); the tool hot-attaches kprobe.multi/uprobe.multi sessions and shows calls/s and p50/p99 live, detaching when the glob changes | kprobe/uprobe sessions, `PERCPU_ARRAY` histograms, TUI | A tiny bpftrace with a UI; link lifecycle |

Warm-ups (an evening each): `bashreadline` (uretprobe on `readline` in `/bin/bash`, shows commands from every shell), `gethostlatency` (uprobes on `getaddrinfo`), `tcpretrans` (tp `tcp:tcp_retransmit_skb`), `killsnoop` (who sends signals to whom), `oomkill`.

**Environment notes (macOS host):** everything here needs a Linux VM with `/sys/kernel/btf/vmlinux` (Lima, OrbStack, UTM, or a privileged container in Docker's VM, after checking its kernel config). Software events, kprobes, fentry, uprobes and USDT work fine there. Hardware PMU events (P1 HW counters, P2, P5, P7, V7, parts of V4) usually **don't** work in Apple-Silicon VMs, and some features are x86-only (LBR, PEBS, `rdpmc` details). For those, use a bare-metal or vPMU-enabled cloud instance; arm64 has its own equivalents (SPE, BRBE). Check feature/kernel-version support on the actual kernel; the version numbers above are approximate.

---

## Track B: OS fundamentals rebuilt in userspace (Go runtime / vLLM style)

| # | Project | What you build | Real-world analog |
|---|---|---|---|
| B1 | **Bounded MPMC queue** | Vyukov MPMC with sequence numbers, benchmarked against channels and a mutex-protected slice | Disruptor, Go `runq` |
| B2 | **Work-stealing scheduler** | Chase-Lev deque plus a mini M:N scheduler with per-worker local queues, a global queue and stealing | Go GMP, Tokio, Rayon |
| B3 | **Locks lab** | Spinlock, ticket lock, MCS lock, futex-based mutex via raw `SYS_FUTEX`; measure fairness/throughput under contention; reproduce Go's mutex starvation mode | Linux qspinlock, `sync.Mutex` |
| B4 | **Size-class allocator** | Thread-cache → central → page-heap allocator over an mmap'd arena, plus a buddy allocator for pages | tcmalloc, Go mcache/mcentral/mheap, Linux buddy + slab |
| B5 | **Paged KV-cache manager** | Block tables, refcounted copy-on-write blocks, prefix sharing via block hashing, LRU eviction | vLLM PagedAttention (really virtual memory) |
| B6 | **Continuous-batching scheduler** | Token-budget request scheduler with preemption (swap vs recompute) on top of B5 | vLLM scheduler, OS preemptive scheduling |
| B7 | **Buffer pool manager** | Fixed frames, pin counts, CLOCK/LRU-K eviction, dirty write-back, `O_DIRECT` + `pread` | Postgres shared buffers, Linux page cache |
| B8 | **WAL + crash recovery** | Checksummed records, group commit, torn-write detection, crash-injection test harness | Postgres/etcd WAL, ext4 journal |
| B9 | **Hierarchical timing wheel** | Timer wheel with cascading, benchmarked against the go-heap heap | Linux timers, Kafka purgatory, Go timers |
| B10 | **RCU / epoch reclamation + seqlock** | Read-mostly concurrent map with epoch-based reclamation | Linux RCU, seqlock for `jiffies` |
| B11 | **Per-CPU overwriting trace buffer** | Lossy flight-recorder ring with sharded buffers and merge-on-read | ftrace, Go flight recorder (extends go-flight-recorder) |
| B12 | **Toy concurrent GC** | Tri-color mark-sweep with a write barrier over a simulated heap | Go GC |
| B13 | **Zero-copy protocol parser** | Resumable state-machine parser for RESP or HTTP/1.1 that handles partial reads | Redis, nginx parser |
| B14 | **SIMD Swiss table** | Open-addressing hash map with 8/16-slot control-byte groups probed via SIMD (builds on the simd example); compare against Go 1.24+ built-in maps | Abseil `flat_hash_map`, Go's Swiss-table maps |
| B15 | **LSM-tree storage engine** | Skiplist memtable → SSTables with block index + bloom filters → leveled compaction; reuse B8 for the WAL and V2 to inject faults | RocksDB, Pebble, LevelDB |
| B16 | **Page-replacement simulator** | CLOCK, CLOCK-Pro, 2Q, ARC, LIRS replayed on *real* page-fault traces captured with V11; plot hit ratio vs cache size | Linux MGLRU, ZFS ARC, Postgres clock sweep |
| B17 | **Deterministic simulation harness** | Single-threaded simulated scheduler, clock, disk and network with a seed-driven fault schedule; run B8/B15 inside it until they break | FoundationDB, TigerBeetle VOPR |

---

## Track C: Low-level Linux

| # | Project | What you build | Linux surface |
|---|---|---|---|
| C1 | **Raw io_uring in Go (no liburing)** | mmap the SQ/CQ rings yourself, then build a `cat`/file server | `io_uring_setup`/`io_uring_enter`, shared rings, memory ordering |
| C2 | **epoll reactor / netpoller** | Edge-triggered event loop, compared against Go's netpoller | `epoll`, nonblocking fds, `eventfd`, `timerfd` |
| C3 | **Mini container runtime** | Namespaces, `pivot_root`, cgroups v2 limits; then trace/police it with A9/A11 | `clone` flags, `unshare`, mounts, cgroupfs |
| C4 | **seccomp sandbox supervisor** | Classic-BPF syscall filter plus `SECCOMP_RET_USER_NOTIF` brokering | seccomp, cBPF (eBPF's ancestor), pidfd |
| C5 | **strace clone** | Syscall decoding with argument pretty-printing | `ptrace`, register ABI, reading tracee memory |
| C6 | **Cross-process shared-memory IPC** | SPSC ring in `memfd` plus futex wakeups, benchmarked against pipes and UDS | `memfd_create`, `mmap`, futex, `SCM_RIGHTS` fd passing |
| C7 | **userfaultfd lazy loader / snapshotter** | Demand-page memory from a file and snapshot dirty pages | `userfaultfd`, `mprotect`, soft-dirty bits (Firecracker, CRIU) |
| C8 | **FUSE filesystem** | Log-structured FS with an inode table, then a crash test (combines with B8) | FUSE, VFS concepts |
| C9 | **ELF loader + symbolizer** | Parse ELF/DWARF, load a static binary by hand; reuse in A3 | ELF, `execve` internals, auxv |
| C10 | **Tiny KVM VMM** | Boot real-mode code, emulate a serial port, then go to long mode | `/dev/kvm` ioctls, page tables, VM exits |
| C11 | **Green threads with an asm context switch** | Hand-written stack switching (covers "Assembly projects") | Calling conventions, stacks, `ucontext` |
| C12 | **Process events without eBPF** | `execsnoop` built on the netlink proc connector, an `ss` clone on `inet_diag`, plus taskstats; compare coverage and overhead with A1 | Netlink (`NETLINK_CONNECTOR`, `NETLINK_SOCK_DIAG`), generic netlink |
| C13 | **Userspace TCP over TUN** | 3-way handshake, retransmit timer (B9), sliding window and congestion control (cf. A15) over a TUN device; `curl` against it | TUN/TAP, `ioctl(TUNSETIFF)`, raw IP |
| C14 | **Landlock + fanotify sandbox** | Unprivileged filesystem/network confinement with Landlock; fanotify permission events (`FAN_OPEN_PERM`) as a userspace "antivirus"; compare with A11's LSM BPF | Landlock syscalls, fanotify |
| C15 | **ublk block device** | Userspace block device served over io_uring (RAM disk, then a compressed or replicated one); put C8 or ext4 on top of it | `ublk`, io_uring passthrough commands |
| C16 | **vDSO from scratch** | Find the vDSO through `AT_SYSINFO_EHDR`, parse its ELF, call `__vdso_clock_gettime` directly; benchmark against the syscall and read the seqlock the kernel uses for it | auxv, vDSO, vvar page |
| C17 | **PID 1 / supervisor** | A tini-like init: reaps zombies, forwards signals, supervises children via pidfd + `waitid(P_PIDFD)`; becomes PID 1 of C3 | pidfd, subreapers (`PR_SET_CHILD_SUBREAPER`), signals |
| C18 | **Signals + `mprotect` tricks** | `SIGSEGV`-driven dirty-page tracking and a write barrier for B12; guard pages; `sigaltstack`; async-signal-safety pitfalls | Signals, `ucontext_t`, `mprotect` |
| C19 | **NUMA + huge pages lab** | THP vs `MAP_HUGETLB` vs 4K; `mbind`/`move_pages`; measure dTLB misses and remote-DRAM accesses with P1/P7 | `madvise`, `mbind`, hugetlbfs, NUMA |

---

## Projects that build on each other

- **Observability:** A1 → A2 → A3 (+ C9 for symbolization) → A4. Ends as a small Parca/bpftrace.
- **Networking:** A6 → A7 → A10 → A12 → A8. Packet parsing, kernel bypass, policy, proxying.
- **Containers / security:** C3 → C4 → A9 → A11. A runtime with syscall, network and exec enforcement.
- **Inference engine core:** B1 → B4 → B5 → B6. A mini vLLM scheduler with a fake model.
- **Storage:** B13 → B8 → B7 → C8 → C1. A tiny storage engine on io_uring.
- **Scheduling:** B2 → A14 → A15. Userspace, then kernel, then network "scheduling".
- **Kernel tracing mechanics:** T1 → T2 → T3 → T4 → T5 → V1. Ends as a retsnoop-style error hunter.
- **Userspace tracing:** U1 → U2 → U3 → U4 → V5/V4. Ends with a self-built USDT library driving real-runtime profilers.
- **perf subsystem:** P1 → P2 → P3 → P4 → P7 → V7. From counting, to sampling, to finding cache-line contention.
- **Memory:** V11 → B16 → C19 → V3 → V13. Watch, simulate, tune, then debug memory.
- **Reliability:** B8 → V2 → B15 → B17. Write storage, break it on purpose, make it deterministic.

Coverage gaps (niche prog types): `lirc`, plus `flow_dissector` unless A18's stretch gets done. `cgroup/sysctl` and `cgroup/dev` are now covered by A18.
