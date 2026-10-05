package server

// limits.go — ограничения частоты (rate limiting): не больше стольких-то
// действий за время с одного IP или от одного пользователя. Это главная
// защита от ботов: от перебора паролей, массовых регистраций, спама
// и попыток «положить» сервер потоком запросов.
//
// Каждое ограничение — «ведро с жетонами» (пакет ratelimit): запас на
// короткий всплеск плюс скорость, с которой запас восстанавливается.
// Человек в эти рамки не упирается, а бот — сразу.

import (
	"fmt"
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/ncmapls/PetWeb/internal/model"
	"github.com/ncmapls/PetWeb/internal/ratelimit"
)

const (
	// uploadPerHour — сколько байт файлов один человек может загрузить за час.
	uploadPerHour = 1 << 30 // 1 ГБ
	// maxTabs — сколько вкладок (соединений /events) может держать один человек.
	maxTabs = 20
)

// limits — все ограничения сайта. Ключ ведра — IP-адрес (до входа),
// id пользователя (после входа) или логин (ошибки входа, см. loginFailKey).
type limits struct {
	requests  *ratelimit.Limiter // любые запросы с одного IP, кроме CSS и JS
	login     *ratelimit.Limiter // попытки входа с одного IP
	loginFail *ratelimit.Limiter // неудачные попытки входа в один аккаунт
	register  *ratelimit.Limiter // регистрации с одного IP
	messages  *ratelimit.Limiter // сообщения от одного пользователя
	newChats  *ratelimit.Limiter // новые собеседники (против рассылки спама незнакомым)
	upload    *ratelimit.Limiter // байты загруженных файлов от одного пользователя
	search    *ratelimit.Limiter // поиск людей
	gifs      *ratelimit.Limiter // поиск GIF
}

// newLimits задаёт ограничения. Every(интервал, запас): «запас» действий
// можно сделать подряд, дальше — по одному за «интервал». Например,
// регистрации: 10 подряд, а дальше одна в 6 минут, то есть 10 в час.
func newLimits() *limits {
	return &limits{
		requests:  ratelimit.Every(time.Second/30, 300), // 300 подряд, дальше 30 в секунду
		login:     ratelimit.Every(6*time.Second, 10),   // 10 подряд, дальше 10 в минуту
		loginFail: ratelimit.Every(time.Minute, 10),     // 10 ошибок, дальше 1 попытка в минуту
		register:  ratelimit.Every(6*time.Minute, 10),   // 10 подряд, дальше 10 в час
		messages:  ratelimit.Every(time.Second, 30),     // 30 подряд, дальше 1 в секунду
		newChats:  ratelimit.Every(3*time.Minute, 20),   // 20 подряд, дальше 20 в час
		search:    ratelimit.Every(time.Second, 30),     // 30 подряд, дальше 1 в секунду
		gifs:      ratelimit.Every(2*time.Second, 20),   // 20 подряд, дальше 1 в 2 секунды
		// Загрузки считаются в байтах: 1 ГБ сразу, дальше 1 ГБ в час.
		upload: ratelimit.New(uploadPerHour/3600, uploadPerHour),
	}
}

// userKey — ключ ведра для пользователя: его id.
func userKey(u *model.User) string { return strconv.FormatInt(u.ID, 10) }

// allowUpload проверяет, не загрузил ли человек за час больше
// uploadPerHour. Считается заявленный размер запроса (Content-Length),
// поэтому лишний файл отклоняется сразу, ещё до приёма. Если размер
// не заявлен, считается самый большой допустимый — limit.
func (s *Server) allowUpload(r *http.Request, me *model.User, limit int64) (ok bool, retry time.Duration) {
	n := r.ContentLength
	if n < 0 || n > limit {
		n = limit
	}
	return s.limits.upload.Allow(userKey(me), float64(n))
}

// limitRequests — middleware: общее ограничение на число запросов с одного
// IP. Оно ловит самых грубых ботов, которые просто заваливают сервер
// запросами. CSS и JS не считаются: они лёгкие, а при каждом открытии
// страницы браузер запрашивает их десятками.
func (s *Server) limitRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			if ok, retry := s.limits.requests.Allow(s.clientIP(r), 1); !ok {
				tooMany(w, r, retry, "Слишком много запросов с вашего адреса")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// tooMany отвечает «429 Too Many Requests»: что случилось и через сколько
// можно повторить. Заголовок Retry-After сообщает то же самое программам.
// JS получает JSON с текстом ошибки, остальные — просто текст.
func tooMany(w http.ResponseWriter, r *http.Request, retry time.Duration, what string) {
	setRetryAfter(w, retry)
	msg := limitMessage(what, retry)
	if wantsJSON(r) {
		writeJSON(w, http.StatusTooManyRequests, errorJSON{msg})
		return
	}
	http.Error(w, msg, http.StatusTooManyRequests)
}

// setRetryAfter ставит заголовок Retry-After — через сколько секунд повторить.
func setRetryAfter(w http.ResponseWriter, retry time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(max(int(math.Ceil(retry.Seconds())), 1)))
}

// limitMessage — сообщение для человека: «Что случилось. Попробуйте через 5 минут.»
func limitMessage(what string, retry time.Duration) string {
	return what + ". Попробуйте " + waitText(retry) + "."
}

// waitText — «через N секунд/минут/часов» с округлением вверх, чтобы
// человек не попробовал чуть раньше, чем можно.
func waitText(d time.Duration) string {
	switch {
	case d <= time.Minute:
		n := max(int(math.Ceil(d.Seconds())), 1)
		return fmt.Sprintf("через %d %s", n, plural(n, "секунду", "секунды", "секунд"))
	case d <= time.Hour:
		n := int(math.Ceil(d.Minutes()))
		return fmt.Sprintf("через %d %s", n, plural(n, "минуту", "минуты", "минут"))
	default:
		n := int(math.Ceil(d.Hours()))
		return fmt.Sprintf("через %d %s", n, plural(n, "час", "часа", "часов"))
	}
}

// plural подбирает форму слова к числу: 1 минуту, 2 минуты, 5 минут,
// 11 минут, 21 минуту.
func plural(n int, one, few, many string) string {
	switch {
	case n%100 >= 11 && n%100 <= 14:
		return many
	case n%10 == 1:
		return one
	case n%10 >= 2 && n%10 <= 4:
		return few
	default:
		return many
	}
}

// ---------- IP-адрес клиента ----------

// clientIP — адрес, с которого пришёл запрос, для ограничений частоты.
//
// Обычно это адрес соединения (r.RemoteAddr). Но если сайт работает
// за прокси (nginx, Cloudflare), все запросы приходят с адреса прокси,
// а настоящий адрес клиента прокси пишет в заголовок. Какому заголовку
// верить, задаёт настройка REAL_IP_HEADER: без неё заголовки игнорируются,
// иначе бот подставлял бы туда случайные адреса и обходил ограничения.
//
// IPv6-адреса считаются по подсетям /64: у одного абонента обычно
// целая такая подсеть, и бот мог бы менять адрес внутри неё.
func (s *Server) clientIP(r *http.Request) string {
	host := ""
	if s.realIPHeader != "" {
		// В X-Forwarded-For адреса идут через запятую: клиент, потом прокси.
		// Последний адрес дописал ближайший к нам прокси — ему и верим.
		value := r.Header.Get(s.realIPHeader)
		host = strings.TrimSpace(value[strings.LastIndexByte(value, ',')+1:])
	}
	if host == "" {
		host, _, _ = net.SplitHostPort(r.RemoteAddr) // "1.2.3.4:5678" → "1.2.3.4"
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	addr = addr.Unmap().WithZone("") // "::ffff:1.2.3.4" → "1.2.3.4"
	if addr.Is6() {
		prefix, _ := addr.Prefix(64)
		return prefix.String()
	}
	return addr.String()
}
