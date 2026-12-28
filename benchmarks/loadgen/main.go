// Load generator: mixes 70% GET /, 20% GET /api/status/bench,
// 10% POST /api/danmaku/bench against a target server and reports
// RPS + latency percentiles.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"sort"
	"sync"
	"time"
)

func main() {
	base := flag.String("url", "http://127.0.0.1:5101", "target base url")
	conc := flag.Int("c", 64, "concurrency")
	dur := flag.Duration("d", 10*time.Second, "measure duration")
	warm := flag.Duration("w", 2*time.Second, "warmup duration")
	flag.Parse()

	client := &http.Client{Transport: &http.Transport{
		MaxIdleConnsPerHost: *conc, MaxConnsPerHost: *conc,
		DisableCompression: true, IdleConnTimeout: 30 * time.Second,
	}}
	postBody := []byte(`{"content":"bench danmaku message","color":"#fb7299","time":1.5}`)

	var mu sync.Mutex
	var latencies []time.Duration
	var total, errs int64

	runPhase := func(d time.Duration) {
		deadline := time.Now().Add(d)
		var wg sync.WaitGroup
		for i := 0; i < *conc; i++ {
			wg.Add(1)
			go func(seed int64) {
				defer wg.Done()
				rng := rand.New(rand.NewSource(seed))
				var local []time.Duration
				var localTotal, localErrs int64
				for time.Now().Before(deadline) {
					t0 := time.Now()
					var status int
					var err error
					switch pick := rng.Float64(); {
					case pick < 0.70:
						var resp *http.Response
						resp, err = client.Get(*base + "/")
						if err == nil {
							io.Copy(io.Discard, resp.Body)
							resp.Body.Close()
							status = resp.StatusCode
						}
					case pick < 0.90:
						var resp *http.Response
						resp, err = client.Get(*base + "/api/status/bench")
						if err == nil {
							io.Copy(io.Discard, resp.Body)
							resp.Body.Close()
							status = resp.StatusCode
						}
					default:
						var resp *http.Response
						resp, err = client.Post(*base+"/api/danmaku/bench", "application/json", bytes.NewReader(postBody))
						if err == nil {
							io.Copy(io.Discard, resp.Body)
							resp.Body.Close()
							status = resp.StatusCode
						}
					}
					dur := time.Since(t0)
					localTotal++
					if err != nil || status != 200 {
						localErrs++
					} else {
						local = append(local, dur)
					}
				}
				mu.Lock()
				latencies = append(latencies, local...)
				total += localTotal
				errs += localErrs
				mu.Unlock()
			}(time.Now().UnixNano() + int64(i))
		}
		wg.Wait()
	}

	runPhase(*warm)
	mu.Lock()
	latencies, total, errs = nil, 0, 0
	mu.Unlock()

	start := time.Now()
	runPhase(*dur)
	elapsed := time.Since(start)

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	pct := func(p float64) time.Duration {
		if len(latencies) == 0 {
			return 0
		}
		return latencies[int(float64(len(latencies)-1)*p)]
	}
	fmt.Printf("requests=%d errors=%d elapsed=%.2fs rps=%.1f p50=%s p95=%s p99=%s\n",
		total, errs, elapsed.Seconds(), float64(total)/elapsed.Seconds(),
		pct(0.50).Round(time.Microsecond), pct(0.95).Round(time.Microsecond),
		pct(0.99).Round(time.Microsecond))
}
