// Package pow — «задачка для браузера» (proof of work) против ботов,
// как в ALTCHA и Friendly Captcha: человек ничего не решает сам,
// за него в фоне считает браузер.
//
// Как это работает:
//  1. Сервер выдаёт задачку: случайную строку nonce и сложность bits.
//     Всё это вместе с временем выдачи подписано секретным ключом
//     (HMAC), поэтому подделать задачку или упростить её нельзя.
//  2. Браузер перебирает числа 0, 1, 2… и для каждого считает
//     SHA-256(nonce + число), пока у хэша не окажется bits нулевых бит
//     в начале. В среднем на это уходит 2^bits попыток: для человека —
//     доля секунды, пока он вводит пароль (web/static/js/pow-worker.js).
//  3. Сервер проверяет ответ одним хэшем — мгновенно. Каждая задачка
//     принимается только один раз, поэтому за каждую попытку входа
//     или регистрации нужно заплатить новой работой.
//
// Ботам, которые рассылают формы тысячами, это дорого, а простые
// скрипты без JavaScript не пройдут проверку вообще.
package pow

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"math/bits"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MaxAge — сколько задачка действует. Страницу входа могут открыть
// и заполнить не сразу, поэтому срок с запасом.
const MaxAge = 2 * time.Hour

// maxAnswerLen — длина ответа (числа). Ответ — одни цифры: так строка
// nonce+ответ всегда помещается в один блок SHA-256 (55 байт), и браузер
// считает хэш быстрее.
const maxAnswerLen = 16

// sweepEvery — как часто забывать использованные задачки с истёкшим сроком.
const sweepEvery = time.Minute

var (
	// ErrMissing — в форме нет задачки или ответа (скорее всего, в браузере выключен JavaScript).
	ErrMissing = errors.New("нет решения задачки")
	// ErrInvalid — задачка поддельная, не для этой формы, или ответ неверный.
	ErrInvalid = errors.New("неверное решение задачки")
	// ErrExpired — задачка устарела.
	ErrExpired = errors.New("задачка устарела")
	// ErrUsed — эта задачка уже была решена и использована.
	ErrUsed = errors.New("задачка уже использована")
)

// Challenge — выданная задачка.
type Challenge struct {
	Token string `json:"token"` // всё вместе с подписью — браузер вернёт его с ответом
	Nonce string `json:"nonce"` // строка, к которой подбирают число
	Bits  int    `json:"bits"`  // сколько нулевых бит нужно в начале хэша
}

// Issuer выдаёт и проверяет задачки.
type Issuer struct {
	key []byte // секрет для подписи; новый при каждом запуске сервера

	mu    sync.Mutex
	used  map[string]time.Time // уже принятые nonce → когда их можно забыть
	swept time.Time
	now   func() time.Time // текущее время; тесты подставляют своё
}

// New создаёт Issuer со случайным ключом. Ключ живёт, пока работает
// сервер: после перезапуска старые задачки не примутся, и список
// использованных можно спокойно начинать с нуля.
func New() *Issuer {
	key := make([]byte, 32)
	rand.Read(key) // в Go 1.24+ rand.Read не возвращает ошибок
	return &Issuer{key: key, used: make(map[string]time.Time), now: time.Now}
}

// Issue выдаёт новую задачку сложностью bits для формы purpose
// ("login", "register"): решение для одной формы не подойдёт к другой.
//
// Токен — это строка "purpose.время.bits.nonce.подпись". Сервер ничего
// не запоминает при выдаче: всё нужное для проверки есть в самом токене.
func (i *Issuer) Issue(purpose string, bits int) Challenge {
	nonce := make([]byte, 16)
	rand.Read(nonce)
	parts := []string{purpose, strconv.FormatInt(i.now().Unix(), 10), strconv.Itoa(bits), hex.EncodeToString(nonce)}
	return Challenge{
		Token: strings.Join(append(parts, i.sign(parts)), "."),
		Nonce: parts[3],
		Bits:  bits,
	}
}

// Verify проверяет ответ answer на задачку token для формы purpose.
// Порядок проверок: подпись → срок → сама работа → «не использована
// ли уже». В конце задачка запоминается как использованная.
func (i *Issuer) Verify(token, answer, purpose string) error {
	if token == "" || answer == "" {
		return ErrMissing
	}
	parts := strings.Split(token, ".")
	if len(parts) != 5 || parts[0] != purpose ||
		!hmac.Equal([]byte(parts[4]), []byte(i.sign(parts[:4]))) {
		return ErrInvalid
	}
	issued, err1 := strconv.ParseInt(parts[1], 10, 64)
	need, err2 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil {
		return ErrInvalid
	}
	now := i.now()
	if now.Sub(time.Unix(issued, 0)) > MaxAge {
		return ErrExpired
	}
	nonce := parts[3]
	if !validAnswer(answer) || ZeroBits(nonce+answer) < need {
		return ErrInvalid
	}

	i.mu.Lock()
	defer i.mu.Unlock()
	i.sweep(now)
	if _, ok := i.used[nonce]; ok {
		return ErrUsed
	}
	i.used[nonce] = time.Unix(issued, 0).Add(MaxAge)
	return nil
}

// sign — подпись частей токена: HMAC-SHA256 секретным ключом (первые
// 16 байт в base64). Без ключа подходящую подпись не подобрать.
func (i *Issuer) sign(parts []string) string {
	mac := hmac.New(sha256.New, i.key)
	mac.Write([]byte(strings.Join(parts, ".")))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:16])
}

// sweep раз в минуту забывает использованные задачки, срок которых
// всё равно вышел: их не примут уже из-за срока. Вызывать только под i.mu.
func (i *Issuer) sweep(now time.Time) {
	if now.Sub(i.swept) < sweepEvery {
		return
	}
	i.swept = now
	for nonce, until := range i.used {
		if now.After(until) {
			delete(i.used, nonce)
		}
	}
}

// validAnswer — ответ состоит только из цифр и не слишком длинный.
func validAnswer(s string) bool {
	if len(s) > maxAnswerLen {
		return false
	}
	for _, c := range []byte(s) {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// ZeroBits — сколько нулевых бит в начале SHA-256 от строки s.
func ZeroBits(s string) int {
	sum := sha256.Sum256([]byte(s))
	n := 0
	for _, b := range sum {
		if b != 0 {
			return n + bits.LeadingZeros8(b)
		}
		n += 8
	}
	return n
}

// Solve решает задачку перебором, как это делает браузер. Нужен для
// тестов (и показывает, что решение — это просто перебор чисел).
func Solve(c Challenge) string {
	for n := 0; ; n++ {
		answer := strconv.Itoa(n)
		if ZeroBits(c.Nonce+answer) >= c.Bits {
			return answer
		}
	}
}
