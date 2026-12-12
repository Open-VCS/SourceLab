package authapi

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const (
	loginMaxBody      = 16 << 10
	loginClientBurst  = 30
	loginAccountBurst = 8
	loginClientRate   = 2 * time.Second
	loginAccountRate  = 15 * time.Second
	loginEntryTTL     = 5 * time.Minute
	loginPruneRate    = time.Minute
	loginKeyLimit     = 4096 // Each dimension has its own independent bound.
	loginHashSlots    = 4
)

type loginBucket struct {
	tokens float64
	at     time.Time
}

type loginLimits struct {
	mu                sync.Mutex
	now               func() time.Time
	key               [32]byte
	clients, accounts map[[32]byte]loginBucket
	slots             chan struct{}
	pruneAt, logAt    time.Time
	rejected          uint64
}

func newLoginLimits() *loginLimits {
	l := &loginLimits{
		now:      time.Now,
		clients:  make(map[[32]byte]loginBucket),
		accounts: make(map[[32]byte]loginBucket),
		slots:    make(chan struct{}, loginHashSlots),
	}
	_, _ = rand.Read(l.key[:])
	return l
}

func (l *loginLimits) hash(key string) (sum [32]byte) {
	m := hmac.New(sha256.New, l.key[:])
	_, _ = m.Write([]byte(key))
	m.Sum(sum[:0])
	return sum
}

func (l *loginLimits) takeClient(client string) time.Duration {
	return l.take(l.clients, l.hash(client), loginClientBurst, loginClientRate)
}

func (l *loginLimits) takeAccount(loginKey [32]byte) time.Duration {
	return l.take(l.accounts, loginKey, loginAccountBurst, loginAccountRate)
}

func (l *loginLimits) take(entries map[[32]byte]loginBucket, key [32]byte, burst float64, interval time.Duration) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if !now.Before(l.pruneAt) {
		for _, dimension := range []map[[32]byte]loginBucket{l.clients, l.accounts} {
			for k, b := range dimension {
				if now.Sub(b.at) >= loginEntryTTL {
					delete(dimension, k)
				}
			}
		}
		l.pruneAt = now.Add(loginPruneRate)
	}
	b, exists := entries[key]
	if !exists {
		if len(entries) >= loginKeyLimit {
			return loginPruneRate // Never evict active guards to admit new keys.
		}
		b = loginBucket{tokens: burst, at: now}
	}
	tokens := replenish(b, now, burst, interval)
	if tokens < 1 {
		return max(time.Duration((1-tokens)*float64(interval)), time.Nanosecond)
	}
	entries[key] = loginBucket{tokens: tokens - 1, at: now}
	return 0
}

func replenish(b loginBucket, now time.Time, burst float64, interval time.Duration) float64 {
	return min(burst, b.tokens+float64(max(now.Sub(b.at), 0))/float64(interval))
}

func (l *loginLimits) refundAccount(key [32]byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if b, exists := l.accounts[key]; exists {
		now := l.now()
		l.accounts[key] = loginBucket{tokens: min(loginAccountBurst, replenish(b, now, loginAccountBurst, loginAccountRate)+1), at: now}
	}
}

func (l *loginLimits) deny(w http.ResponseWriter, delay time.Duration) {
	l.mu.Lock()
	l.rejected++
	now := l.now()
	var count uint64
	if !now.Before(l.logAt) {
		count, l.rejected = l.rejected, 0
		l.logAt = now.Add(time.Minute)
	}
	l.mu.Unlock()
	if count != 0 {
		log.Printf("versionlab: login rate limiter denied %d requests since last report", count)
	}
	seconds := max(int((delay+time.Second-1)/time.Second), 1)
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	w.Header().Set("Cache-Control", "no-store")
	WriteError(w, newError(http.StatusTooManyRequests, "too many sign-in attempts; try again later"))
}
