package cache

import (
	"sync"
	"testing"
	"time"
)

func TestGetMiss(t *testing.T) {
	c := New()
	_, ok := c.Get("missing")
	if ok {
		t.Fatal("expected miss on empty cache")
	}
}

func TestSetThenGet(t *testing.T) {
	c := New()
	c.Set("k", []byte("hello"), time.Minute)
	data, ok := c.Get("k")
	if !ok {
		t.Fatal("expected hit after Set")
	}
	if string(data) != "hello" {
		t.Fatalf("got %q, want %q", data, "hello")
	}
}

func TestExpiredEntryMisses(t *testing.T) {
	c := New()
	c.Set("k", []byte("v"), -time.Second) // already expired
	_, ok := c.Get("k")
	if ok {
		t.Fatal("expected miss for expired entry")
	}
}

func TestMultipleKeys(t *testing.T) {
	c := New()
	c.Set("a", []byte("1"), time.Minute)
	c.Set("b", []byte("2"), time.Minute)

	a, ok := c.Get("a")
	if !ok || string(a) != "1" {
		t.Fatalf("key a: got %q ok=%v", a, ok)
	}
	b, ok := c.Get("b")
	if !ok || string(b) != "2" {
		t.Fatalf("key b: got %q ok=%v", b, ok)
	}
}

func TestOverwrite(t *testing.T) {
	c := New()
	c.Set("k", []byte("first"), time.Minute)
	c.Set("k", []byte("second"), time.Minute)
	data, ok := c.Get("k")
	if !ok || string(data) != "second" {
		t.Fatalf("got %q ok=%v, want second", data, ok)
	}
}

func TestConcurrentAccess(t *testing.T) {
	c := New()
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(2)
		key := string(rune('a' + i%26))
		go func() {
			defer wg.Done()
			c.Set(key, []byte(key), time.Minute)
		}()
		go func() {
			defer wg.Done()
			c.Get(key)
		}()
	}
	wg.Wait()
}
