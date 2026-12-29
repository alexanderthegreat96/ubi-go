package cache

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alexanderthegreat96/envparser/v3"
)

const testRetryInterval = 20 * time.Millisecond

func testCache(t *testing.T, host, port string, out io.Writer) *Cache {
	t.Helper()
	env := &envparser.EnvData{EnvContents: map[string]any{
		"REDIS_HOST": host, "REDIS_PORT": port, "REDIS_PASS": "", "REDIS_GLOBAL_CACHE_KEY": "test",
	}}
	c := newCache(env, log.New(out, "", 0), testRetryInterval)
	t.Cleanup(func() { c.Close() })
	return c
}

func mustPut(t *testing.T, c *Cache, key, value string, ttl int) {
	t.Helper()
	if _, err := c.Put(context.Background(), key, value, ttl); err != nil {
		t.Fatalf("Put %s: %v", key, err)
	}
}

// value returns "" for a miss, and fails the test on any other error.
func value(t *testing.T, c *Cache, key string) string {
	t.Helper()
	result, err := c.Get(context.Background(), key)
	if err != nil && err != ErrCacheMiss {
		t.Fatalf("Get %s: %v", key, err)
	}
	return result.Data
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func TestCache_WithoutRedisHostUsesMemory(t *testing.T) {
	c := testCache(t, "", "6379", io.Discard)
	ctx := context.Background()

	mustPut(t, c, "k", "v", 60)
	if got := value(t, c, "k"); got != "v" {
		t.Errorf("got %q", got)
	}
	if ok, err := c.Exists(ctx, "k"); !ok || err != nil {
		t.Errorf("Exists: %v, %v", ok, err)
	}
	if _, err := c.Delete(ctx, "k"); err != nil {
		t.Errorf("Delete: %v", err)
	}
	if _, err := c.Get(ctx, "k"); err != ErrCacheMiss {
		t.Errorf("after Delete: expected ErrCacheMiss, got %v", err)
	}
	if n := len(c.memory.pendingChanges()); n != 0 {
		t.Errorf("%d changes wait for a Redis that is not configured", n)
	}

	mustPut(t, c, "k", "v", 60)
	if _, err := c.ClearCache(ctx, ""); err != nil || value(t, c, "k") != "" {
		t.Errorf("ClearCache: %v", err)
	}
}

func TestCache_QueuesFailFastWithoutRedis(t *testing.T) {
	c := testCache(t, "", "6379", io.Discard)
	ctx := context.Background()
	_, enqueue := c.EnqueueItem(ctx, "q", "item")
	_, unique := c.EnqueueItemUnique(ctx, "q", "item", "id")
	_, dequeue := c.DequeueItem(ctx, "q", 0) // 0 waits forever in Redis
	for name, err := range map[string]error{"enqueue": enqueue, "unique": unique, "dequeue": dequeue} {
		if !errors.Is(err, ErrRedisUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := c.ProcessQueue(ctx, "q", func(string) error { return nil }, true, 0); err != nil {
		t.Errorf("ProcessQueue: %v", err)
	}
}

func TestMemoryStore_TTL(t *testing.T) {
	m := newMemoryStore(10)
	m.set("short", "v", 20*time.Millisecond, false)
	m.set("forever", "v", 0, false)
	if _, ok := m.get("short"); !ok {
		t.Error("expired too early")
	}
	time.Sleep(40 * time.Millisecond)
	if _, ok := m.get("short"); ok {
		t.Error("returned an expired entry")
	}
	if _, ok := m.get("forever"); !ok {
		t.Error("ttl 0 should never expire")
	}
	if len(m.entries) != 1 || m.recent.Len() != 1 {
		t.Error("the expired entry was not removed")
	}
}

func TestMemoryStore_EvictsLeastRecentlyUsed(t *testing.T) {
	m := newMemoryStore(3)
	for _, key := range []string{"a", "b", "c"} {
		m.set(key, key, time.Minute, false)
	}
	m.get("a")
	m.set("d", "d", time.Minute, false)
	m.delete("e", true) // recorded deletions count towards the limit too
	if len(m.entries) != 3 || m.recent.Len() != 3 {
		t.Errorf("expected 3 entries, got %d and %d", len(m.entries), m.recent.Len())
	}
	if _, ok := m.get("a"); !ok {
		t.Error("evicted a recently used entry")
	}
	if _, ok := m.get("b"); ok {
		t.Error("kept the least recently used entry")
	}
}

func TestCache_StaysFastWhenRedisHangs(t *testing.T) {
	// Accepts connections and never answers, the slowest way to be down.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	start := time.Now()
	c := testCache(t, "127.0.0.1", strconv.Itoa(listener.Addr().(*net.TCPAddr).Port), io.Discard)
	if took := time.Since(start); took > redisOperationTimeout+time.Second {
		t.Errorf("startup took %s", took)
	}

	start = time.Now()
	mustPut(t, c, "k", "v", 60)
	for range 100 {
		if got := value(t, c, "k"); got != "v" {
			t.Fatalf("got %q", got)
		}
	}
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("requests took %s", took)
	}
}

func TestCache_SurvivesOutageAndRecovers(t *testing.T) {
	redis := startFakeRedis(t)
	var logs lockedBuffer
	c := testCache(t, "127.0.0.1", redis.port(), &logs)
	ctx := context.Background()

	mustPut(t, c, "session", "old", 60)
	mustPut(t, c, "kept", "v", 60)
	mustPut(t, c, "removed", "v", 60)
	if got, _ := redis.get("test:session"); got != "old" {
		t.Fatalf("not written to redis: %q", got)
	}

	redis.stop()
	if got := value(t, c, "kept"); got != "v" {
		t.Errorf("recent data was lost with redis: %q", got)
	}
	mustPut(t, c, "session", "new", 60)
	mustPut(t, c, "short", "v", 1)
	if _, err := c.Delete(ctx, "removed"); err != nil {
		t.Errorf("Delete during outage: %v", err)
	}
	if got := value(t, c, "session"); got != "new" {
		t.Errorf("during outage: %q", got)
	}

	redis.start()
	waitFor(t, "recovery", func() bool { return !c.isDown() })
	if got := value(t, c, "session"); got != "new" {
		t.Errorf("the old value came back from redis: %q", got)
	}
	if got := value(t, c, "removed"); got != "" {
		t.Errorf("a deleted value came back from redis: %q", got)
	}
	redis.mu.Lock()
	if ttl := redis.ttlMs["test:session"]; ttl <= 0 || ttl > 60_000 {
		t.Errorf("copied with a ttl of %d ms", ttl)
	}
	redis.mu.Unlock()

	mustPut(t, c, "after", "v", 60)
	if _, ok := redis.get("test:after"); !ok {
		t.Error("redis is not used after recovery")
	}
	if got := logs.String(); strings.Count(got, "\n") != 2 {
		t.Errorf("expected one line per state change, got:\n%s", got)
	}
}

func TestCache_ConnectsToRedisStartedLater(t *testing.T) {
	redis := startFakeRedis(t)
	redis.stop()
	c := testCache(t, "127.0.0.1", redis.port(), io.Discard)
	mustPut(t, c, "k", "v", 60)

	redis.start()
	waitFor(t, "recovery", func() bool { return !c.isDown() })
	if got, _ := redis.get("test:k"); got != "v" {
		t.Errorf("not copied to redis: %q", got)
	}
}

func TestCache_ReadOnlyRedisCountsAsDown(t *testing.T) {
	redis := startFakeRedis(t)
	c := testCache(t, "127.0.0.1", redis.port(), io.Discard)
	redis.setReadOnly(true)
	mustPut(t, c, "k", "v", 60)
	time.Sleep(5 * testRetryInterval)
	if !c.isDown() || value(t, c, "k") != "v" {
		t.Error("expected to keep using memory")
	}
	redis.setReadOnly(false)
	waitFor(t, "recovery", func() bool { return !c.isDown() })
}

func TestCache_CancelledCallerIsNotAnOutage(t *testing.T) {
	c := testCache(t, "127.0.0.1", startFakeRedis(t).port(), io.Discard)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Get(ctx, "k"); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if c.isDown() {
		t.Error("redis was marked as down")
	}
}

func TestCache_ConcurrentUseDuringOutages(t *testing.T) {
	redis := startFakeRedis(t)
	c := testCache(t, "127.0.0.1", redis.port(), io.Discard)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			key := strconv.Itoa(i)
			for n := 0; ; n++ {
				select {
				case <-stop:
					return
				default:
				}
				want := strconv.Itoa(n)
				if _, err := c.Put(context.Background(), key, want, 60); err != nil {
					t.Errorf("Put: %v", err)
					return
				}
				if got, err := c.Get(context.Background(), key); err != nil || got.Data != want {
					t.Errorf("wrote %s, read %q, %v", want, got.Data, err)
					return
				}
			}
		})
	}
	for range 3 {
		time.Sleep(30 * time.Millisecond)
		redis.stop()
		time.Sleep(30 * time.Millisecond)
		redis.start()
		waitFor(t, "recovery", func() bool { return !c.isDown() })
	}
	close(stop)
	wg.Wait()
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
