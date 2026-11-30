#!/usr/bin/env bash
# Measures detur's real RAM (RSS) and CPU (vCPU) at idle and under realistic mixed load.
# Builds the production static binary (CGO_ENABLED=0, -ldflags="-s -w") and runs against a temp SQLite DB.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
TMP="$(mktemp -d "${TMPDIR:-/tmp}/detur-bench.XXXXXX")"
PID=""

cleanup() {
  if [[ -n "$PID" ]] && kill -0 "$PID" 2>/dev/null; then
    kill "$PID" 2>/dev/null || true
    wait "$PID" 2>/dev/null || true
  fi
  rm -rf "$TMP"
}
trap cleanup EXIT

if lsof -iTCP:8080 -sTCP:LISTEN >/dev/null 2>&1 || lsof -iTCP:8081 -sTCP:LISTEN >/dev/null 2>&1; then
  echo "error: ports 8080 or 8081 already in use; stop running detur first" >&2
  exit 1
fi

echo "Building production binary..."
(cd "$ROOT/server" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$TMP/detur" ./cmd/detur)
BIN_BYTES=$(wc -c < "$TMP/detur" | tr -d ' ')
BIN_MB=$(awk -v b="$BIN_BYTES" 'BEGIN { printf "%.1f", b / 1048576 }')

if [[ ! -d "$ROOT/portal/dist" ]]; then
  echo "Building portal..."
  (cd "$ROOT/portal" && bun run build >/dev/null)
fi

# Small Go load driver (stdlib only) so the benchmark has zero external deps.
cat > "$TMP/load.go" <<'EOF'
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

func main() {
	rps := flag.Int("rps", 20, "requests per second")
	dur := flag.Duration("dur", 15*time.Second, "duration")
	appID := flag.String("app", "", "app id")
	apiKey := flag.String("key", "", "api key")
	flag.Parse()

	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			MaxIdleConns:        64,
			MaxIdleConnsPerHost: 64,
			IdleConnTimeout:     30 * time.Second,
		},
	}

	var total, errs atomic.Int64
	var mu sync.Mutex
	latencies := make([]float64, 0, (*rps)*int(dur.Seconds())+100)

	interval := time.Second / time.Duration(*rps)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	stop := time.After(*dur)
	var wg sync.WaitGroup
	var seq atomic.Int64

	iosUA := "Mozilla/5.0 (iPhone; CPU iPhone OS 18_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.2 Mobile/15E148 Safari/604.1"

	for {
		select {
		case <-stop:
			wg.Wait()
			slices.Sort(latencies)
			p50, p95 := 0.0, 0.0
			if n := len(latencies); n > 0 {
				p50 = latencies[n*50/100]
				p95 = latencies[n*95/100]
			}
			fmt.Printf("reqs=%d errs=%d p50=%.2fms p95=%.2fms\n", total.Load(), errs.Load(), p50, p95)
			if errs.Load() > 0 {
				os.Exit(1)
			}
			return
		case <-ticker.C:
			n := seq.Add(1)
			wg.Add(1)
			go func(i int64) {
				defer wg.Done()
				t0 := time.Now()
				var req *http.Request
				var err error
				ip := fmt.Sprintf("203.0.113.%d", (i%250)+1)
				linkKey := fmt.Sprintf("bench-%d", i%10)

				switch i % 10 {
				case 0, 1, 2, 3: // 40% mobile click (writes click + 302)
					u := fmt.Sprintf("http://127.0.0.1:8080/%s?_dt=1&screen=390x844x3&tz=America/New_York", linkKey)
					req, err = http.NewRequest("GET", u, nil)
					if err == nil {
						req.Header.Set("User-Agent", iosUA)
						req.Header.Set("X-Forwarded-For", ip)
					}
				case 4, 5: // 20% SDK match-link (probabilistic match + install)
					body, _ := json.Marshal(map[string]any{
						"model":         "iPhone15,2",
						"manufacturer":  "Apple",
						"systemVersion": "18.2",
						"screenWidth":   390,
						"screenHeight":  844,
						"scale":         3,
						"locale":        []map[string]string{{"languageTag": "en-US"}},
						"timezone":      "America/New_York",
						"userAgent":     iosUA,
						"timestamp":     time.Now().UnixMilli(),
					})
					req, err = http.NewRequest("POST", "http://127.0.0.1:8080/api/link/match-link", bytes.NewReader(body))
					if err == nil {
						req.Header.Set("Content-Type", "application/json")
						req.Header.Set("Authorization", "Bearer "+*apiKey)
						req.Header.Set("X-App-ID", *appID)
						req.Header.Set("X-SDK", "react-native/2.3.1")
						req.Header.Set("X-Forwarded-For", ip)
					}
				case 6, 7: // 20% SDK analytics event
					body, _ := json.Marshal(map[string]any{
						"eventName": "purchase",
						"deviceId":  fmt.Sprintf("dev-%d", i%500),
						"data":      map[string]any{"link": linkKey},
					})
					req, err = http.NewRequest("POST", "http://127.0.0.1:8080/api/analytics/event", bytes.NewReader(body))
					if err == nil {
						req.Header.Set("Content-Type", "application/json")
						req.Header.Set("Authorization", "Bearer "+*apiKey)
						req.Header.Set("X-App-ID", *appID)
						req.Header.Set("X-SDK", "react-native/2.3.1")
					}
				case 8: // 10% Portal analytics query
					req, err = http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:8081/api/apps/%s/analytics?days=7", *appID), nil)
				case 9: // 10% Portal UI static page
					req, err = http.NewRequest("GET", "http://127.0.0.1:8081/", nil)
				}
				if err != nil {
					errs.Add(1)
					return
				}
				resp, err := client.Do(req)
				if err != nil {
					errs.Add(1)
					return
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				total.Add(1)
				if resp.StatusCode >= 500 || (resp.StatusCode >= 400 && resp.StatusCode != 404) {
					errs.Add(1)
				}
				ms := float64(time.Since(t0).Microseconds()) / 1000.0
				mu.Lock()
				latencies = append(latencies, ms)
				mu.Unlock()
			}(n)
		}
	}
}
EOF
(cd "$TMP" && go build -o "$TMP/load" "$TMP/load.go")

# Start detur from repo root so portal/dist is served (exec so $PID is detur, not subshell).
(cd "$ROOT" && exec env DB_PATH="$TMP/detur.db" DOMAIN=localhost TRUST_PROXY=1 "$TMP/detur" -portal-addr=127.0.0.1:8081 >"$TMP/detur.log" 2>&1) &
PID=$!

for _ in $(seq 1 50); do
  if curl -sf http://127.0.0.1:8080/health >/dev/null 2>&1; then
    break
  fi
  sleep 0.1
done
curl -sf http://127.0.0.1:8080/health >/dev/null

# Parse ps time (M:SS.cc or H:MM:SS.cc or MM:SS) into seconds.
cpu_seconds() {
  local raw
  raw=$(ps -o time= -p "$PID" | tr -d ' ')
  awk -v t="$raw" 'BEGIN {
    n = split(t, a, ":")
    if (n == 2) printf "%.4f", a[1]*60 + a[2]
    else if (n == 3) printf "%.4f", a[1]*3600 + a[2]*60 + a[3]
    else printf "0"
  }'
}

rss_kib() {
  ps -o rss= -p "$PID" | tr -d ' '
}

now_s() {
  python3 -c 'import time; print(f"{time.monotonic():.4f}")'
}

measure_phase() {
  local name="$1"
  local secs="$2"
  shift 2
  local c0 t0 c1 t1 peak=0 sum=0 cnt=0 r
  c0=$(cpu_seconds)
  t0=$(now_s)

  local load_out=""
  if [[ $# -gt 0 ]]; then
    "$@" >"$TMP/load.out" &
    local lpid=$!
    while kill -0 "$lpid" 2>/dev/null; do
      r=$(rss_kib)
      (( r > peak )) && peak=$r
      sum=$((sum + r))
      cnt=$((cnt + 1))
      sleep 0.25
    done
    wait "$lpid"
    load_out=$(cat "$TMP/load.out")
  else
    local end_count=$((secs * 4))
    for _ in $(seq 1 "$end_count"); do
      r=$(rss_kib)
      (( r > peak )) && peak=$r
      sum=$((sum + r))
      cnt=$((cnt + 1))
      sleep 0.25
    done
  fi

  c1=$(cpu_seconds)
  t1=$(now_s)
  local avg_mb peak_mb vcpu
  avg_mb=$(awk -v s="$sum" -v n="$cnt" 'BEGIN { printf "%.1f", (s / n) / 1024 }')
  peak_mb=$(awk -v p="$peak" 'BEGIN { printf "%.1f", p / 1024 }')
  vcpu=$(awk -v c0="$c0" -v c1="$c1" -v t0="$t0" -v t1="$t1" 'BEGIN {
    dt = t1 - t0; dc = c1 - c0; if (dt <= 0) dt = 1; printf "%.4f", dc / dt
  }')
  printf "%-18s  RSS avg %5s MB  peak %5s MB  CPU %s vCPU  %s\n" "$name" "$avg_mb" "$peak_mb" "$vcpu" "$load_out"
}

echo ""
echo "Host:   $(uname -srm) ($(sysctl -n machdep.cpu.brand_string 2>/dev/null || uname -p))"
echo "Go:     $(go version | awk '{print $3}')"
echo "Binary: ${BIN_MB} MB (CGO_ENABLED=0, -s -w)"
echo ""

# 1. Cold idle (before any traffic)
sleep 1
measure_phase "Idle (cold)" 5

# 2. Seed app + 10 links via portal API
APP_JSON=$(curl -sf -X POST http://127.0.0.1:8081/api/apps \
  -H "Content-Type: application/json" \
  -d '{"name":"BenchApp"}')
APP_ID=$(python3 -c 'import json,sys; d=json.loads(sys.argv[1]); print(d["id"])' "$APP_JSON")
API_KEY=$(python3 -c 'import json,sys; d=json.loads(sys.argv[1]); print(d["apiKey"])' "$APP_JSON")

for i in $(seq 0 9); do
  curl -sf -X POST "http://127.0.0.1:8081/api/apps/$APP_ID/links" \
    -H "Content-Type: application/json" \
    -d "{\"key\":\"bench-$i\",\"url\":\"/item/$i\",\"ios\":\"https://apps.apple.com/app/id123456\",\"android\":\"https://play.google.com/store/apps/details?id=com.example.app\",\"fallbackUrl\":\"https://example.com/item/$i\"}" >/dev/null
done

# 3. Steady load: 20 req/s (~1.7M req/day)
measure_phase "20 req/s (15s)" 15 "$TMP/load" -rps 20 -dur 15s -app "$APP_ID" -key "$API_KEY"

# 4. Higher load: 100 req/s (~8.6M req/day)
measure_phase "100 req/s (15s)" 15 "$TMP/load" -rps 100 -dur 15s -app "$APP_ID" -key "$API_KEY"

# 5. Settled idle after load
sleep 2
measure_phase "Idle (after load)" 5

DB_KB=$(du -k "$TMP/detur.db" | awk '{print $1}')
echo ""
echo "Temp DB size: ${DB_KB} KB"
