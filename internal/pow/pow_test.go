package pow

import (
	"crypto/sha256"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// newTestIssuer — Issuer с подменёнными часами.
func newTestIssuer() (*Issuer, *time.Time) {
	now := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	i := New()
	i.now = func() time.Time { return now }
	return i, &now
}

func TestSolveAndVerify(t *testing.T) {
	i, _ := newTestIssuer()
	c := i.Issue("login", 10)
	if c.Bits != 10 || len(c.Nonce) != 32 || !strings.HasPrefix(c.Token, "login.") {
		t.Fatalf("задачка: %+v", c)
	}
	answer := Solve(c)
	if ZeroBits(c.Nonce+answer) < 10 {
		t.Fatalf("Solve нашёл неверный ответ %s", answer)
	}
	if err := i.Verify(c.Token, answer, "login"); err != nil {
		t.Fatalf("верный ответ не принят: %v", err)
	}
	// Второй раз то же решение не принимается.
	if err := i.Verify(c.Token, answer, "login"); !errors.Is(err, ErrUsed) {
		t.Errorf("повторное решение: %v, ожидали ErrUsed", err)
	}
}

func TestVerifyRejects(t *testing.T) {
	i, now := newTestIssuer()
	c := i.Issue("register", 12)
	answer := Solve(c)

	// Неверный ответ: первое число, которое не подходит.
	wrong := ""
	for n := 0; wrong == ""; n++ {
		if s := strconv.Itoa(n); ZeroBits(c.Nonce+s) < 12 {
			wrong = s
		}
	}

	// Подделка: та же задачка, но «попроще» (сложность 1 вместо 12).
	parts := strings.Split(c.Token, ".")
	parts[2] = "1"
	easier := strings.Join(parts, ".")

	other := New() // задачка, подписанная чужим ключом (например, до перезапуска)
	foreign := other.Issue("register", 12)

	cases := []struct {
		name, token, answer, purpose string
		want                         error
	}{
		{"нет ответа (выключен JS)", c.Token, "", "register", ErrMissing},
		{"нет задачки", "", answer, "register", ErrMissing},
		{"другая форма", c.Token, answer, "login", ErrInvalid},
		{"неверный ответ", c.Token, wrong, "register", ErrInvalid},
		{"не цифры", c.Token, "12a", "register", ErrInvalid},
		{"слишком длинный ответ", c.Token, strings.Repeat("1", 17), "register", ErrInvalid},
		{"упрощённая задачка", easier, answer, "register", ErrInvalid},
		{"чужой ключ", foreign.Token, Solve(foreign), "register", ErrInvalid},
		{"мусор", "a.b.c", "1", "register", ErrInvalid},
	}
	for _, tc := range cases {
		if err := i.Verify(tc.token, tc.answer, tc.purpose); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, ожидали %v", tc.name, err, tc.want)
		}
	}

	// Ни одна неудачная проверка не «сожгла» задачку: верный ответ проходит.
	if err := i.Verify(c.Token, answer, "register"); err != nil {
		t.Errorf("верный ответ после неудачных попыток: %v", err)
	}

	// Устаревшая задачка.
	old := i.Issue("register", 4)
	*now = now.Add(MaxAge + time.Second)
	if err := i.Verify(old.Token, Solve(old), "register"); !errors.Is(err, ErrExpired) {
		t.Errorf("устаревшая задачка: %v, ожидали ErrExpired", err)
	}
}

func TestUsedAreForgottenAfterExpiry(t *testing.T) {
	i, now := newTestIssuer()
	for range 5 {
		c := i.Issue("login", 1)
		if err := i.Verify(c.Token, Solve(c), "login"); err != nil {
			t.Fatal(err)
		}
	}
	if len(i.used) != 5 {
		t.Fatalf("запомнено %d задачек, ожидали 5", len(i.used))
	}
	*now = now.Add(MaxAge + time.Minute)
	c := i.Issue("login", 1)
	if err := i.Verify(c.Token, Solve(c), "login"); err != nil {
		t.Fatal(err)
	}
	if len(i.used) != 1 {
		t.Errorf("после уборки осталось %d, ожидали 1", len(i.used))
	}
}

func TestZeroBits(t *testing.T) {
	// SHA-256("abc") = ba7816bf… — первый байт 0xba, нулевых бит нет.
	if n := ZeroBits("abc"); n != 0 {
		t.Errorf("ZeroBits(abc) = %d", n)
	}
	// Сверяем с самым простым подсчётом — бит за битом. Среди 5000 строк
	// примерно у 20 первый байт нулевой, так что проверяется и счёт
	// через границу байта.
	longest := 0
	for n := range 5000 {
		s := strconv.Itoa(n)
		sum := sha256.Sum256([]byte(s))
		want := 0
		for want < 256 && sum[want/8]&(0x80>>(want%8)) == 0 {
			want++
		}
		if got := ZeroBits(s); got != want {
			t.Fatalf("ZeroBits(%q) = %d, ожидали %d", s, got, want)
		}
		longest = max(longest, want)
	}
	if longest < 9 {
		t.Errorf("не попалось ни одного хэша с нулевым первым байтом (максимум %d бит)", longest)
	}
}

func TestVerifyOnceConcurrently(t *testing.T) {
	// Одно и то же решение прислали 20 раз одновременно — принять его
	// можно только один раз.
	i, _ := newTestIssuer()
	c := i.Issue("login", 8)
	answer := Solve(c)
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if i.Verify(c.Token, answer, "login") == nil {
				accepted.Add(1)
			}
		})
	}
	wg.Wait()
	if n := accepted.Load(); n != 1 {
		t.Errorf("решение принято %d раз, ожидали 1", n)
	}
}
