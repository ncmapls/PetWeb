// Package ratelimit ограничивает, как часто можно делать действие, —
// по алгоритму «ведро с жетонами» (token bucket).
//
// Как это работает. У каждого ключа (IP-адреса, пользователя, логина)
// своё ведро на burst жетонов. Каждое действие забирает жетон, а ведро
// само понемногу наполняется — rate жетонов в секунду. Пока жетоны есть,
// действия проходят: поэтому разрешены короткие всплески (например,
// отправить 10 фото подряд). Когда ведро пустое — ждём, пока накапает.
//
// Ведро хранит всего два числа: сколько в нём было жетонов и когда.
// Сколько накапало с тех пор, считается при каждом обращении. Полное
// ведро ничем не отличается от «ещё не созданного», поэтому такие вёдра
// время от времени выбрасываются, и память не растёт бесконечно.
package ratelimit

import (
	"math"
	"sync"
	"time"
)

// sweepEvery — как часто выбрасывать полные (ненужные) вёдра.
const sweepEvery = time.Minute

// Limiter — набор вёдер с одинаковыми правилами.
type Limiter struct {
	rate  float64 // сколько жетонов добавляется в секунду
	burst float64 // ёмкость ведра

	mu      sync.Mutex // к вёдрам обращаются из разных запросов одновременно
	buckets map[string]*bucket
	swept   time.Time
	now     func() time.Time // текущее время; тесты подставляют своё
}

// bucket — ведро одного ключа: сколько было жетонов в момент at.
type bucket struct {
	tokens float64
	at     time.Time
}

// New создаёт ограничитель: rate жетонов в секунду, ведро на burst жетонов.
func New(rate, burst float64) *Limiter {
	return &Limiter{rate: rate, burst: burst, buckets: make(map[string]*bucket), now: time.Now}
}

// Every — то же, что New, но понятнее для людей: «один жетон каждые
// interval, запас burst». Every(6*time.Second, 10) — 10 действий подряд,
// а дальше по одному раз в 6 секунд (10 в минуту).
func Every(interval time.Duration, burst int) *Limiter {
	return New(1/interval.Seconds(), float64(burst))
}

// Allow пытается забрать n жетонов из ведра key. Если их хватает —
// забирает и возвращает true. Если нет — ничего не трогает и сообщает,
// через сколько времени жетонов станет достаточно.
// Больше, чем помещается в ведро, забрать нельзя, поэтому n не может
// превышать burst (иначе действие не прошло бы никогда).
func (l *Limiter) Allow(key string, n float64) (ok bool, retry time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n = math.Min(n, l.burst)
	b := l.fill(key)
	if b.tokens >= n {
		b.tokens -= n
		return true, 0
	}
	return false, l.wait(b, n)
}

// Wait сообщает, через сколько в ведре key появится хотя бы один жетон
// (0 — уже есть). Ничего не забирает: так можно проверить запрет заранее.
func (l *Limiter) Wait(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.fill(key)
	if b.tokens >= 1 {
		return 0
	}
	return l.wait(b, 1)
}

// Reset снова наполняет ведро key (например, после успешного входа
// ошибки, сделанные раньше, больше не считаются).
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.buckets, key)
}

// fill возвращает ведро key, добавив в него жетоны, накапавшие с прошлого
// раза. Нового ключа ещё нет — его ведро полное. Вызывать только под l.mu.
func (l *Limiter) fill(key string) *bucket {
	now := l.now()
	l.sweep(now)
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.burst, at: now}
		l.buckets[key] = b
		return b
	}
	b.tokens = math.Min(l.burst, b.tokens+now.Sub(b.at).Seconds()*l.rate)
	b.at = now
	return b
}

// wait — через сколько в ведре b будет n жетонов.
func (l *Limiter) wait(b *bucket, n float64) time.Duration {
	return time.Duration((n - b.tokens) / l.rate * float64(time.Second))
}

// sweep раз в минуту выбрасывает вёдра, которые уже успели наполниться:
// они ничего не помнят, и хранить их незачем. Вызывать только под l.mu.
func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.swept) < sweepEvery {
		return
	}
	l.swept = now
	for key, b := range l.buckets {
		if b.tokens+now.Sub(b.at).Seconds()*l.rate >= l.burst {
			delete(l.buckets, key)
		}
	}
}

// Len — сколько вёдер сейчас хранится (для тестов).
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}
