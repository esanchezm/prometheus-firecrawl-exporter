# 01 · Bind before probing and stop workers cleanly

**P1 · Reproduced** · [Index](README.md)

In [main.go](../main.go#L28-L42), `ListenAndServe` races the probe goroutines. The listener can fail after traffic has already left the process. In 50 launches with an occupied loopback port and a local readiness stub, every process failed to bind and the stub still received 24 requests. The exact count depends on scheduling. Optional probes can incur charges.

The [loop](../main.go#L45-L60) also records a canceled request before checking the parent context. Canceling a blocked request produced one run and one failure. [loop_test.go](../loop_test.go) currently expects the canceled second attempt to count. Shutdown waits for HTTP handlers only.

## Work

- [ ] Extract a testable `run(ctx, cfg) error`. Open the TCP listener synchronously and return any bind error before starting workers. Use `Server.Serve` on that listener. Keep process exit and signal handling in `main`.
- [ ] Give workers a shared cancelable context and track their completion. On a signal or unexpected serve error, cancel all workers, shut down the server and wait for worker exit within the existing five-second budget. Force-close remaining connections on expiry. Return unexpected errors to the caller.
- [ ] Drop attempts interrupted by parent cancellation before recording. Keep per-attempt deadlines as failures when the parent is live. Preserve the immediate first attempt, delay after completion, independent workers and zero automatic retries.
- [ ] Split the loop test into scheduled rerun, deadline and cancellation cases. Use a blocked handler and channels to observe cancellation. Keep one integration test for the real HTTP mux, including `/-/healthy`, `/metrics`, unsupported methods and unknown paths.

## Acceptance

1. Hold a listener open, pass its address to `run` and assert a startup error with zero requests to the stub. An invalid listen address also fails before any probe.
2. Cancel during an in-flight call and during the interval wait. Both return promptly, the upstream observes cancellation where applicable, and counters and the previous snapshot stay unchanged. A genuine timeout increments both counters once.
3. Run `go test -race -count=20 -run 'Test(Run|ProbeLoop|Shutdown)' ./...` with the new tests. Verify an unexpected server failure stops all workers and a normal SIGTERM exits successfully.
