package interproc

import (
	"strings"
	"testing"
)

func TestCallEffectsAndLockOrderCycles(t *testing.T) {
	sources := map[string][]byte{
		"pkg/svc/service.go": []byte(`package svc
import "database/sql"
func loadUser(db *sql.DB, id string) { _ = db.QueryRow("SELECT name FROM users WHERE id=?", id) }
func fetchProfile(db *sql.DB, id string) { loadUser(db, id) }
func SyncUsers(db *sql.DB, ids []string) {
	for _, id := range ids {
		fetchProfile(db, id)
	}
}
func FanOutUsers(db *sql.DB, ids []string) {
	for _, id := range ids {
		go fetchProfile(db, id)
	}
}
`),
		"pkg/cache/locks.go": []byte(`package cache
import "sync"
type Store struct { muA sync.Mutex; muB sync.Mutex }
func (s *Store) PathAB() {
	s.muA.Lock()
	defer s.muA.Unlock()
	s.muB.Lock()
	s.muB.Unlock()
}
func (s *Store) PathBA() {
	s.muB.Lock()
	defer s.muB.Unlock()
	s.muA.Lock()
	s.muA.Unlock()
}
`),
		"app/service.py": []byte(`def query_db(cur, uid):
    cur.execute("SELECT * FROM users WHERE id=%s", (uid,))

def load_profile(cur, uid):
    return query_db(cur, uid)

def sync_all(cur, ids):
    for uid in ids:
        load_profile(cur, uid)
`),
	}
	findings := ScanCorpusCallEffects(sources)
	var sawGoLoop, sawPyLoop, sawABBA, sawFanOutFP bool
	for _, f := range findings {
		if f.File == "pkg/svc/service.go" && f.Kind == "transitive_loop_io" {
			if f.Symbol == "SyncUsers" && len(f.Witness) >= 3 {
				sawGoLoop = true
			}
			if f.Symbol == "FanOutUsers" {
				sawFanOutFP = true
			}
		}
		if f.File == "app/service.py" && f.Kind == "transitive_loop_io" {
			sawPyLoop = true
		}
		if f.File == "pkg/cache/locks.go" && f.Kind == "lock_order_cycle" {
			sawABBA = true
		}
	}
	if !sawGoLoop || !sawPyLoop || !sawABBA || sawFanOutFP {
		t.Fatalf("unexpected call_effects findings: goLoop=%v pyLoop=%v abba=%v fanOutFP=%v all=%+v", sawGoLoop, sawPyLoop, sawABBA, sawFanOutFP, findings)
	}
}

func TestResourceLifecycleAndRetryIdempotency(t *testing.T) {
	sources := map[string][]byte{
		"pkg/io/leak.go": []byte(`package io
import (
	"context"
	"os"
)
func LeakyRead(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	_ = f.Name()
	return nil
}
func CleanRead(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_ = f.Name()
	return nil
}
func FactoryOpen(path string) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	return f, nil
}
func LeakyCtx() {
	ctx, cancel := context.WithCancel(context.Background())
	_ = ctx
	_ = cancel
}
`),
		"web/Clock.svelte": []byte(`<script lang="ts">
const id = setInterval(() => { console.log("tick"); }, 1000);
</script>`),
		"web/CleanClock.svelte": []byte(`<script lang="ts">
import { onDestroy } from 'svelte';
const id = setInterval(() => { console.log("tick"); }, 1000);
onDestroy(() => clearInterval(id));
</script>`),
		"pkg/net/retry.go": []byte(`package net
import (
	"database/sql"
	"net/http"
	"time"
)
func StormRetry(url string) {
	for attempt := 0; attempt < 5; attempt++ {
		resp, err := http.Get(url)
		if err == nil {
			_ = resp.Body.Close()
			return
		}
	}
}
func NonIdempotentInsert(db *sql.DB) {
	for attempt := 0; attempt < 3; attempt++ {
		_, _ = db.Exec("INSERT INTO orders (id) VALUES (?)", attempt)
		time.Sleep(time.Second)
	}
}
func SafeUpsertRetry(db *sql.DB) {
	for attempt := 0; attempt < 3; attempt++ {
		_, _ = db.Exec("INSERT INTO orders (id) VALUES (?) ON CONFLICT(id) DO NOTHING", attempt)
		time.Sleep(time.Second)
	}
}
`),
	}
	leaks := ScanCorpusResourceLifecycles(sources)
	if len(leaks) != 3 {
		t.Fatalf("expected 3 resource leaks (LeakyRead, LeakyCtx, Clock.svelte), got %d: %+v", len(leaks), leaks)
	}
	retries := ScanCorpusRetryIdempotency(sources)
	var sawStorm, sawInsert, sawSafeFP bool
	for _, r := range retries {
		if r.Symbol == "StormRetry" && r.Kind == "retry_storm_no_backoff" {
			sawStorm = true
		}
		if r.Symbol == "NonIdempotentInsert" && r.Kind == "non_idempotent_retry" {
			sawInsert = true
		}
		if r.Symbol == "SafeUpsertRetry" {
			sawSafeFP = true
		}
	}
	if !sawStorm || !sawInsert || sawSafeFP {
		t.Fatalf("unexpected retry findings: storm=%v insert=%v safeFP=%v all=%+v", sawStorm, sawInsert, sawSafeFP, retries)
	}
}

func TestWireConservationClosureRacesAndTestOracle(t *testing.T) {
	sources := map[string][]byte{
		"srv/sessions.go": []byte(`package srv
import (
	"encoding/json"
	"net/http"
)
type SessionSummaryDTO struct {
	SessionCount int ` + "`json:\"sessionCount\"`" + `
	ActiveCount  int ` + "`json:\"activeCount\"`" + `
}
func register(mux *http.ServeMux) {
	mux.HandleFunc("/api/sessions", handleSessions)
}
func handleSessions(w http.ResponseWriter, r *http.Request) {
	_ = json.NewEncoder(w).Encode(SessionSummaryDTO{SessionCount: 3})
}
`),
		"ui/sessions.ts": []byte(`export async function loadSessions() {
	const res = await fetch('/api/sessions');
	const data = await res.json();
	return data.sessions_count + data.sessionCount;
}
export async function externalFetch() {
	const res = await fetch('https://api.github.com/repos/mgantlett/nomos');
	const gh = await res.json();
	return gh.stargazers_count;
}
`),
		"pkg/conc/races.go": []byte(`package conc
import "sync"
func UnsyncedRace(items []string) {
	counts := map[string]int{}
	for _, name := range items {
		go func(k string) {
			counts["total"] = 1
		}(name)
	}
}
func SyncedSafe(items []string) {
	var mu sync.Mutex
	counts := map[string]int{}
	for _, name := range items {
		go func(k string) {
			mu.Lock()
			counts["total"] = 1
			mu.Unlock()
		}(name)
	}
}
`),
		"ui/sessions.test.ts": []byte(`it('echoes mock without calling prod', () => {
	const fn = vi.fn().mockReturnValue(42);
	expect(fn()).toBe(42);
});
it('calls prod cleanly', async () => {
	const res = await loadSessions();
	expect(res).toBe(3);
});
`),
	}
	wire := ScanCorpusWireConservation(sources)
	if len(wire) != 1 || !strings.Contains(wire[0].Detail, "sessions_count") {
		t.Fatalf("expected 1 wire_field_drift for sessions_count, got %+v", wire)
	}
	races := ScanCorpusClosureRaces(sources)
	if len(races) != 1 || races[0].Symbol != "UnsyncedRace" {
		t.Fatalf("expected 1 closure_capture_race in UnsyncedRace, got %+v", races)
	}
	oracles := ScanCorpusTestOracles(sources)
	if len(oracles) != 1 || oracles[0].Kind != "mock_echo_tautology" {
		t.Fatalf("expected 1 mock_echo_tautology, got %+v", oracles)
	}
}

func TestCallEffectsPrecisionAndExternalLockIO(t *testing.T) {
	sources := map[string][]byte{
		"pkg/mem/store.go": []byte(`package mem
import (
	"database/sql"
	"sync"
)
type Store struct { mu sync.Mutex; db *sql.DB }
func (s *Store) Get(id string) { _ = s.db.QueryRow("SELECT id FROM m WHERE id=?", id) }
func (s *Store) Save(id string) { _, _ = s.db.Exec("INSERT INTO m VALUES (?)", id) }
func (s *Store) SaveLocked(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Save(id)
}
`),
		"pkg/parser/tags.go": []byte(`package parser
import "reflect"
func extractKey(raw string) string { return reflect.StructTag(raw).Get("json") }
func ParseAll(tags []string) []string {
	var out []string
	for _, raw := range tags {
		out = append(out, extractKey(raw))
	}
	return out
}
`),
		"pkg/api/handler.go": []byte(`package api
import (
	"net/http"
	"sync"
)
type Handler struct { mu sync.Mutex; store interface{ Save(string) } }
func fetchRemote(u string) { _, _ = http.Get(u) }
func fetchWrap(u string) { fetchRemote(u) }
func (h *Handler) PersistAll(ids []string) {
	for _, id := range ids {
		h.saveOne(id)
	}
}
func (h *Handler) saveOne(id string) { h.store.Save(id) }
func (h *Handler) LockedNetCall(u string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	fetchWrap(u)
}
`),
	}
	findings := ScanCorpusCallEffects(sources)
	var sawTagFP, sawSQLiteLockFP, sawCrossPkgLoop, sawLockedNet bool
	for _, f := range findings {
		if f.File == "pkg/parser/tags.go" {
			sawTagFP = true
		}
		if f.File == "pkg/mem/store.go" && f.Kind == "transitive_lock_held_io" {
			sawSQLiteLockFP = true
		}
		if f.File == "pkg/api/handler.go" && f.Kind == "transitive_loop_io" && f.Symbol == "PersistAll" {
			sawCrossPkgLoop = true
		}
		if f.File == "pkg/api/handler.go" && f.Kind == "transitive_lock_held_io" && f.Symbol == "LockedNetCall" {
			sawLockedNet = true
		}
	}
	if sawTagFP || sawSQLiteLockFP || !sawCrossPkgLoop || !sawLockedNet {
		t.Fatalf("precision regression: tagFP=%v sqliteLockFP=%v crossPkgLoop=%v lockedNet=%v all=%+v",
			sawTagFP, sawSQLiteLockFP, sawCrossPkgLoop, sawLockedNet, findings)
	}
}

func TestInterprocDogfoodPrecisionCalibrations(t *testing.T) {
	sources := map[string][]byte{
		"pkg/fanout/wg.go": []byte(`package fanout
import "sync"
func DisjointFanOut() (int, int) {
	var a, b int
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); a = 1 }()
	go func() { defer wg.Done(); b = 2 }()
	wg.Wait()
	return a, b
}
func SharedWriterRace() int {
	var shared int
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); shared = 1 }()
	go func() { defer wg.Done(); shared = 2 }()
	wg.Wait()
	return shared
}
`),
		"pkg/http/handler.go": []byte(`package handler
import "net/http"
type Filter struct { Topic string }
type Store struct{}
func (s *Store) Query(f Filter) ([]string, error) { return nil, nil }
func Serve(w http.ResponseWriter, r *http.Request, st *Store) {
	q := r.URL.Query()
	_ = q.Get("id")
	recs, _ := st.Query(Filter{Topic: "a"})
	for _, x := range recs {
		_ = x
	}
}
`),
		"pkg/pump/loop.go": []byte(`package pump
import "database/sql"
func runSQL(db *sql.DB) { _ = db.QueryRow("SELECT 1") }
func handleEvent(db *sql.DB) { runSQL(db) }
func EventPump(db *sql.DB, ch <-chan int) {
	for {
		select {
		case <-ch:
			handleEvent(db)
		}
	}
}
func ReadClientWebSocketFrame() []byte { return nil }
func WSFramePump(db *sql.DB) {
	for {
		if len(ReadClientWebSocketFrame()) > 0 {
			handleEvent(db)
		}
	}
}
`),
		"web/chat.ts": []byte(`async function fetchStream(url: string) { return fetch(url); }
async function streamDialogue(url: string) { return fetchStream(url); }
export async function dispatch(items: any[]) {
	const hist = items.filter((m) => !!m).map((m) => ({ role: m.role }));
	return await streamDialogue('/api/chat');
}
`),
	}
	rep := ScanAll(sources)
	if len(rep.ResourceLeaks) != 0 {
		t.Fatalf("expected 0 resource leaks on URL.Query/struct-filter Query, got %+v", rep.ResourceLeaks)
	}
	if len(rep.CallEffects) != 0 {
		t.Fatalf("expected 0 call effects on event pump & TS .filter().map() before fetch, got %+v", rep.CallEffects)
	}
	if len(rep.ClosureRaces) != 2 || rep.ClosureRaces[0].Symbol != "SharedWriterRace" {
		t.Fatalf("expected SharedWriterRace flagged and DisjointFanOut exempt, got %+v", rep.ClosureRaces)
	}
}
