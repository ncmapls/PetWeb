package ratelimit

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// clock — подменённые часы: время идёт, только когда тест скажет.
type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestLimiter(interval time.Duration, burst int) (*Limiter, *clock) {
	c := &clock{t: time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)}
	l := Every(interval, burst)
	l.now = c.now
	return l, c
}

func TestBurstThenRefill(t *testing.T) {
	l, c := newTestLimiter(time.Second, 3)

	for i := 1; i <= 3; i++ {
		if ok, _ := l.Allow("ip", 1); !ok {
			t.Fatalf("действие %d из запаса должно пройти", i)
		}
	}
	ok, retry := l.Allow("ip", 1)
	if ok || retry != time.Second {
		t.Fatalf("четвёртое подряд: ok=%v, ждать %s (ожидали отказ и 1s)", ok, retry)
	}
	// Другой ключ — своё ведро.
	if ok, _ := l.Allow("другой", 1); !ok {
		t.Error("у другого ключа своё ведро")
	}
	// Через секунду накапал один жетон.
	c.advance(time.Second)
	if ok, _ := l.Allow("ip", 1); !ok {
		t.Error("через секунду должен появиться жетон")
	}
	if ok, _ := l.Allow("ip", 1); ok {
		t.Error("накапал только один жетон")
	}
	// Ведро не переполняется: через час в нём всё равно 3 жетона.
	c.advance(time.Hour)
	for i := 0; i < 3; i++ {
		l.Allow("ip", 1)
	}
	if ok, _ := l.Allow("ip", 1); ok {
		t.Error("в ведре не может быть больше burst жетонов")
	}
}

func TestWaitAndReset(t *testing.T) {
	l, c := newTestLimiter(time.Minute, 2)
	if l.Wait("acc") != 0 {
		t.Error("у нового ключа жетоны есть")
	}
	l.Allow("acc", 1)
	l.Allow("acc", 1)
	if w := l.Wait("acc"); w != time.Minute {
		t.Errorf("Wait = %s, ожидали 1m", w)
	}
	c.advance(30 * time.Second)
	if w := l.Wait("acc"); w != 30*time.Second {
		t.Errorf("Wait через 30 с = %s", w)
	}
	l.Reset("acc")
	if l.Wait("acc") != 0 {
		t.Error("после Reset ведро снова полное")
	}
}

func TestAllowMany(t *testing.T) {
	l, _ := newTestLimiter(time.Millisecond, 1000) // например, байты
	if ok, _ := l.Allow("u", 600); !ok {
		t.Fatal("600 из 1000 должны пройти")
	}
	if ok, retry := l.Allow("u", 600); ok || retry != 200*time.Millisecond {
		t.Errorf("ещё 600: ok=%v, ждать %s (ожидали 200ms)", ok, retry)
	}
	// Больше ёмкости ведра — считается как «всё ведро», а не «никогда».
	l2, c := newTestLimiter(time.Millisecond, 10)
	c.advance(time.Second)
	if ok, _ := l2.Allow("u", 1e9); !ok {
		t.Error("запрос больше ёмкости должен пройти, когда ведро полное")
	}
}

func TestSweepForgetsFullBuckets(t *testing.T) {
	l, c := newTestLimiter(time.Second, 2)
	for i := 0; i < 100; i++ {
		l.Allow(string(rune('a'+i%26))+string(rune('A'+i/26)), 1)
	}
	if l.Len() != 100 {
		t.Fatalf("вёдер %d, ожидали 100", l.Len())
	}
	c.advance(2 * time.Minute) // все успели наполниться
	l.Allow("новый", 1)
	if l.Len() != 1 {
		t.Errorf("после уборки осталось %d вёдер, ожидали 1", l.Len())
	}
}

func TestConcurrentAllow(t *testing.T) {
	// Время стоит, жетоны не прибавляются: сколько бы горутин ни просили
	// одновременно, выдано должно быть ровно столько, сколько было в ведре.
	l, _ := newTestLimiter(time.Hour, 1000)
	var granted atomic.Int64
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			for range 100 {
				if ok, _ := l.Allow("ip", 1); ok {
					granted.Add(1)
				}
			}
		})
	}
	wg.Wait()
	if n := granted.Load(); n != 1000 {
		t.Errorf("выдано %d жетонов из 1000", n)
	}
}
