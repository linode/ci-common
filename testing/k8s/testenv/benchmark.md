# TestEnv Performance Benchmark Results

## Summary

The testenv package supports two modes for running controller-runtime based controllers:

- **FakeManager**: An in-memory test environment using controller-runtime's fake client
- **EnvTest**: A base Kubernetes environment using real kube-apiserver and etcd processes

This document analyzes the performance characteristics of each mode.

**Key Finding**: FakeManager is **1,386x faster** than EnvTest, with the tradeoff being reduced functionality (no webhook support, simplified API semantics).

---

## Test Environment

- **Hardware**: Apple M2 Pro (arm64)
- **OS**: macOS (darwin)
- **Samples**: 20 iterations per benchmark
- **Parallelism**: Sequential execution (no parallel runs)

```bash
go install golang.org/x/perf/cmd/benchstat@latest
go test -bench=. -count=20 > bench.txt && benchstat bench.txt
```

### Tasks

Each benchmark sampled the following tasks:
- Startup
- Create an informer for watching namespaces
- Create a namespace
- Ensure the cache has synced
- Fetch the created namespace from the cache

---

## Performance Metrics Explained

### Wall Clock Time (sec/op)
**What it measures**: Total elapsed time for one complete test operation, including CPU work and all waiting.

| Implementation | Time per Operation | Variance |
|----------------|-------------------|----------|
| FakeManager    | 2.264 ms          | ±1%      |
| EnvTest        | 3.137 s           | ±14%     |
| **Ratio**      | **1,386x slower** |          |

**Analysis**:
- **FakeManager (2.3ms)**: Extremely fast and consistent. The ±1% variance indicates rock-solid performance with minimal system noise.
- **EnvTest (3.1s)**: The bulk of this time is spent starting and stopping kube-apiserver and etcd subprocesses. The ±14% variance is normal for subprocess-based operations due to OS scheduler variability and system load.

**Practical Impact**: 
- Running 1,000 tests with FakeManager: **2.3 seconds**
- Running 1,000 tests with EnvTest: **52 minutes**

---

### CPU Time (user-sec/op + sys-sec/op)
**What it measures**: Actual CPU time consumed, split between:
- **User time**: Application code execution
- **System time**: Kernel operations (syscalls, I/O, process management)

| Implementation | User CPU | System CPU | Total CPU | CPU Efficiency |
|----------------|----------|------------|-----------|----------------|
| FakeManager    | 3.203 ms | 0.099 ms   | 3.30 ms   | 146% (3.30ms / 2.26ms) |
| EnvTest        | 29.63 ms | 29.05 ms   | 58.68 ms  | 1.9% (58.68ms / 3,137ms) |

**Analysis**:

**FakeManager**: 
- Total CPU (3.3ms) is **greater than** wall time (2.3ms), which indicates parallel CPU usage across the 12 cores (`-12` suffix)
- Minimal system time (0.099ms) means almost pure application logic
- Highly CPU-efficient

**EnvTest**:
- Total CPU (58.7ms) is only **1.9%** of wall time (3,137ms)
- **98.1% of the time is spent waiting** for subprocess startup, IPC, and synchronization
- Nearly equal user/system time (29ms each) indicates heavy kernel involvement in process management
- The actual test work is fast (~60ms), but subprocess overhead dominates

---

### Context Switches
**What it measures**: How often the OS scheduler interrupts or yields the process.

#### Involuntary Context Switches (involuntary-ctx-switches/op)
**When it happens**: OS preempts your process to give CPU to another process (indicates CPU contention).

| Implementation | Count | Variance |
|----------------|-------|----------|
| FakeManager    | 9.05  | ±16%     |
| EnvTest        | 1,873 | ±3%      |
| **Ratio**      | **207x more** |  |

**Analysis**:
- **FakeManager (9)**: Minimal preemption. The process mostly runs to completion without interruption.
- **EnvTest (1,873)**: The OS is constantly interrupting execution to schedule other processes (kube-apiserver, etcd, their child processes). This indicates heavy multi-process activity and CPU scheduling pressure.

#### Voluntary Context Switches (voluntary-ctx-switches/op)
**When it happens**: Your process yields the CPU voluntarily (usually waiting for I/O, locks, or synchronization).

| Implementation | Count | Variance |
|----------------|-------|----------|
| FakeManager    | 0.237 | ±20%     |
| EnvTest        | 38.00 | ±26%     |
| **Ratio**      | **160x more** |  |

**Analysis**:
- **FakeManager (0.24)**: Almost never waits. Pure in-memory operations require minimal blocking.
- **EnvTest (38)**: Frequently yields while waiting for:
  - Subprocess startup
  - Inter-process communication
  - API server readiness checks
  - Network socket operations (even though localhost)

---

### Disk I/O (inblock/op + outblock/op)
**What it measures**: Number of block device read/write operations.

| Implementation | Reads | Writes |
|----------------|-------|--------|
| FakeManager    | 0     | 0      |
| EnvTest        | 0     | 0      |

**Analysis**: Both show zero disk I/O, which means:
- File system cache is working effectively
- Binaries and libraries are already in memory
- Temporary files (if any) are buffered
- Metrics capture granularity may be insufficient for detecting minimal I/O

This is expected for repeated benchmark runs where the OS has cached all necessary data.

---

## Detailed Comparison

### FakeManager Characteristics

**Strengths**:
- ✅ **1,386x faster** than EnvTest
- ✅ **Rock-solid consistency** (±1% variance)
- ✅ Minimal system overhead (pure CPU-bound work)
- ✅ No subprocess management
- ✅ Ideal for rapid development iteration
- ✅ Perfect for CI/CD pipelines

**Limitations**:
- ❌ Cannot test webhooks (no real API server)
- ❌ Simplified API semantics (fake client behavior differs from real Kubernetes)
- ❌ No validation of webhook configurations
- ❌ Limited support for complex API server features

**Best Used For**:
- Unit tests of controller reconciliation logic
- Testing CRUD operations on custom resources
- Development-time fast feedback loops
- Large test suites (1000+ tests)

---

### EnvTest Characteristics

**Strengths**:
- ✅ Real kube-apiserver and etcd
- ✅ Full webhook support (mutating, validating)
- ✅ Production-like API behavior
- ✅ Tests complex Kubernetes features
- ✅ Validates webhook configurations

**Costs**:
- ⚠️ **1,386x slower** than FakeManager
- ⚠️ 98% of time spent waiting for subprocess startup
- ⚠️ 207x more CPU scheduling overhead
- ⚠️ 14% variance in timing (subprocess startup is non-deterministic)
- ⚠️ Heavy system resource usage (multiple processes)

**Best Used For**:
- Integration tests requiring webhooks
- Validating admission control logic
- Testing features that require real API server semantics
- Smoke tests before production deployment
- Limited test suites where accuracy > speed

---

## Recommendations

### Test Suite Strategy

1. **Default to FakeManager** for the majority of tests:

```go
// Fast unit test - 2.3ms
te := New(setupManager).Run(m)
```

2. **Use EnvTest selectively** for webhook and integration tests:

```go
// Comprehensive integration test - 3.1s
te := New(setupManager, WithEnvTest(true)).Run(m)
```

3. **Organize by speed**:

```bash
# Fast unit tests (default)
go test ./...

# Slower integration tests (opt-in)
go test ./... -tags=integration
```

### Performance Optimization
For suites with mixed requirements:

- Run 90% of tests with FakeManager
- Run 10% critical path tests with EnvTest
- Net speedup: ~12x faster than all-EnvTest approach

**Example**: 1,000 tests split 900/100

- All EnvTest: 52 minutes
- Mixed (900 FakeManager + 100 EnvTest): ~5 minutes (2s + 314s)

---

## Variance Analysis

### FakeManager: ±1-2% (Excellent)
The low variance indicates:
- Deterministic execution path
- No external dependencies
- Minimal OS scheduler impact
- Reproducible performance

### EnvTest: ±14% (Acceptable for Subprocess Work)
The higher variance comes from:
- Subprocess startup time variability
- OS scheduler decisions
- System load fluctuations
- Process initialization ordering

**Typical EnvTest timing distribution**:
- Fastest: 2.1s (line 23 in bench.txt)
- Median: 3.1s
- Slowest: 4.1s (line 34 in bench.txt)
- Outlier: One sample at 3.9s

This variance is **normal and acceptable** for integration testing with real processes.

---

## Conclusion

The benchmark demonstrates a clear **speed vs. fidelity tradeoff**:

- **FakeManager** provides blazing-fast test execution (2.3ms) with minimal overhead, perfect for the bulk of controller unit tests
- **EnvTest** provides production-like behavior (3.1s per test) at significant performance cost, necessary only when testing webhooks or complex API semantics

**Recommended approach**: Use FakeManager as the default, reserving EnvTest for specific integration tests that require its capabilities. This hybrid strategy can achieve **12-25x speedup** compared to using EnvTest exclusively, while maintaining comprehensive test coverage.

The dramatic performance difference (1,386x) is not a weakness of EnvTest—it's the inherent cost of starting real Kubernetes components. The key is choosing the right tool for each test's requirements.
