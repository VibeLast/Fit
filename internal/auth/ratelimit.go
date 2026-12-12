package auth

import (
	"sync"
	"time"
)

type LoginLimiter struct {
	mu     sync.Mutex
	global []time.Time
	perIP  map[string][]time.Time
}

func (l *LoginLimiter) Allow(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.perIP == nil {
		l.perIP = make(map[string][]time.Time)
	}
	cutoff := now.Add(-time.Minute)
	l.global = recent(l.global, cutoff)
	for address, attempts := range l.perIP {
		attempts = recent(attempts, cutoff)
		if len(attempts) == 0 {
			delete(l.perIP, address)
		} else {
			l.perIP[address] = attempts
		}
	}
	if len(l.global) >= 20 || len(l.perIP[ip]) >= 5 {
		return false
	}
	l.global = append(l.global, now)
	l.perIP[ip] = append(l.perIP[ip], now)
	return true
}

func recent(times []time.Time, cutoff time.Time) []time.Time {
	for len(times) > 0 && !times[0].After(cutoff) {
		times = times[1:]
	}
	return times
}
