// Package giphy ищет и скачивает GIF через GIPHY API
// (https://developers.giphy.com).
//
// Для работы нужен ключ API — его бесплатно выдают на сайте GIPHY,
// а серверу передают в переменной окружения GIPHY_API_KEY. Без ключа
// клиент «выключен» (Enabled() == false): поиск недоступен, а свои GIF
// в чатах работают как обычно.
//
// Ключ остаётся на сервере: браузер ищет через наш адрес /api/gifs,
// а уже сервер обращается к GIPHY.
//
// Бесплатный ключ GIPHY разрешает всего 100 запросов в час на весь сайт,
// поэтому клиент бережёт их:
//   - ответы на поиск помнятся 10 минут: «популярные» и одинаковые
//     запросы разных людей уходят в GIPHY один раз;
//   - адреса файлов из результатов поиска тоже запоминаются, и отправка
//     найденной гифки не требует ещё одного запроса к API;
//   - общий лимит (GIPHY_LIMIT запросов в час) не даёт одному человеку
//     или боту потратить все запросы ключа за остальных.
package giphy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ncmapls/PetWeb/internal/ratelimit"
)

// DefaultBaseURL — адрес GIPHY API.
const DefaultBaseURL = "https://api.giphy.com/v1"

// DefaultPerHour — сколько запросов в час разрешает бесплатный (beta) ключ GIPHY.
const DefaultPerHour = 100

const (
	searchLimit = 24      // сколько гифок показывать за раз
	rating      = "pg-13" // возрастной рейтинг: без откровенного контента
	maxMP4Size  = 8 << 20 // оригинальное видео больше 8 МБ не берём — берём уменьшенное
	maxJSONSize = 4 << 20 // предел для ответа API, чтобы не читать бесконечно

	cacheTTL    = 10 * time.Minute // сколько помнить ответы GIPHY
	maxSearches = 500              // сколько разных поисковых запросов помнить
	maxMedia    = 10000            // сколько адресов файлов гифок помнить
)

var (
	// ErrDisabled — нет ключа API, поиск выключен.
	ErrDisabled = errors.New("поиск GIF не настроен: нет ключа GIPHY_API_KEY")
	// ErrNotFound — такой гифки на GIPHY нет.
	ErrNotFound = errors.New("GIF не найден")
)

// BusyError — запросы к GIPHY на этот час закончились (см. GIPHY_LIMIT).
// Retry — через сколько можно будет сделать следующий.
type BusyError struct{ Retry time.Duration }

func (e *BusyError) Error() string {
	return fmt.Sprintf("лимит запросов к GIPHY исчерпан, следующий — через %s", e.Retry.Round(time.Second))
}

// idRe — так выглядят id гифок GIPHY: только латиница и цифры.
// Проверка не даёт подставить в адрес запроса что-то постороннее.
var idRe = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)

// Client — клиент GIPHY API.
type Client struct {
	key   string
	base  *url.URL // адрес API; в тестах — поддельный сервер
	http  *http.Client
	limit *ratelimit.Limiter // общий на весь сайт лимит запросов к API

	mu       sync.Mutex               // кэш читают и пишут разные запросы одновременно
	searches map[string]entry[[]GIF]  // поисковый запрос → найденные гифки
	media    map[string]entry[string] // id гифки → адрес её файла (из результатов поиска)
	now      func() time.Time         // текущее время; тесты подставляют своё
}

// entry — запись в кэше: значение и когда оно устареет. [T any] — это
// «обобщённый» тип: одна запись подходит и для списка гифок, и для адреса.
type entry[T any] struct {
	value   T
	expires time.Time
}

// New создаёт клиент. key — ключ API ("" — поиск выключен),
// baseURL — адрес API ("" — настоящий GIPHY), perHour — сколько
// запросов к API можно делать в час (0 — DefaultPerHour).
//
// Лимит устроен как «ведро с жетонами» (пакет ratelimit): десятая часть
// часового лимита доступна сразу, остальное восстанавливается равномерно.
func New(key, baseURL string, perHour int) (*Client, error) {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	base, err := url.Parse(strings.TrimSuffix(baseURL, "/"))
	if err != nil || base.Host == "" {
		return nil, fmt.Errorf("некорректный адрес GIPHY API %q", baseURL)
	}
	if perHour <= 0 {
		perHour = DefaultPerHour
	}
	return &Client{
		key:      key,
		base:     base,
		http:     &http.Client{Timeout: 15 * time.Second},
		limit:    ratelimit.New(float64(perHour)/3600, float64(max(perHour/10, 1))),
		searches: make(map[string]entry[[]GIF]),
		media:    make(map[string]entry[string]),
		now:      time.Now,
	}, nil
}

// Enabled сообщает, что ключ задан и поиском можно пользоваться.
func (c *Client) Enabled() bool { return c != nil && c.key != "" }

// GIF — найденная гифка для сетки в панели.
type GIF struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Preview string `json:"preview"` // небольшая анимированная картинка шириной 200px
	Width   int    `json:"width"`   // размеры превью — чтобы сетка не прыгала при загрузке
	Height  int    `json:"height"`
}

// rendition — один из вариантов гифки в ответе GIPHY: оригинал,
// уменьшенная копия и т.д. Числа GIPHY присылает строками.
type rendition struct {
	URL     string `json:"url"`
	Width   string `json:"width"`
	Height  string `json:"height"`
	MP4     string `json:"mp4"`
	MP4Size string `json:"mp4_size"`
	WebP    string `json:"webp"`
}

// apiGIF — гифка в ответе GIPHY (только нужные нам поля).
type apiGIF struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Images struct {
		Original   rendition `json:"original"`
		FixedWidth rendition `json:"fixed_width"`
	} `json:"images"`
}

// Search ищет гифки по запросу; пустой запрос — популярные сейчас.
// Ответ на тот же запрос (без учёта регистра) 10 минут берётся из кэша.
func (c *Client) Search(ctx context.Context, query string) ([]GIF, error) {
	if !c.Enabled() {
		return nil, ErrDisabled
	}
	key := strings.ToLower(query)
	if gifs, ok := c.cachedSearch(key); ok {
		return gifs, nil
	}
	if err := c.take(); err != nil {
		return nil, err
	}
	params := url.Values{"api_key": {c.key}, "limit": {strconv.Itoa(searchLimit)}, "rating": {rating}}
	endpoint := "gifs/trending"
	if query != "" {
		endpoint = "gifs/search"
		params.Set("q", query)
		params.Set("lang", "ru")
	}
	var resp struct {
		Data []apiGIF `json:"data"`
	}
	if err := c.get(ctx, endpoint, params, &resp); err != nil {
		return nil, err
	}

	gifs := make([]GIF, 0, len(resp.Data))
	files := make(map[string]string, len(resp.Data)) // id → адрес файла для скачивания
	for _, g := range resp.Data {
		fw := g.Images.FixedWidth
		preview := fw.WebP // WebP легче, чем GIF
		if preview == "" {
			preview = fw.URL
		}
		if preview == "" || !idRe.MatchString(g.ID) {
			continue
		}
		w, _ := strconv.Atoi(fw.Width)
		h, _ := strconv.Atoi(fw.Height)
		gifs = append(gifs, GIF{ID: g.ID, Title: g.Title, Preview: preview, Width: w, Height: h})
		if file := pickMedia(g); file != "" {
			files[g.ID] = file
		}
	}
	c.remember(key, gifs, files)
	return gifs, nil
}

// Open скачивает гифку с GIPHY, чтобы сохранить её у нас. Возвращает
// тело ответа — его нужно закрыть.
//
// Как это работает: берём адрес файла гифки — из недавних результатов
// поиска или, если их уже нет, спрашиваем у API по id, — и скачиваем
// его, но только если адрес ведёт на сам GIPHY (trusted). Иначе ответ
// API мог бы заставить наш сервер скачать что угодно откуда угодно.
func (c *Client) Open(ctx context.Context, id string) (io.ReadCloser, error) {
	if !c.Enabled() {
		return nil, ErrDisabled
	}
	if !idRe.MatchString(id) {
		return nil, ErrNotFound
	}
	file, ok := c.cachedMedia(id)
	if !ok {
		if err := c.take(); err != nil {
			return nil, err
		}
		var resp struct {
			Data apiGIF `json:"data"`
		}
		if err := c.get(ctx, "gifs/"+id, url.Values{"api_key": {c.key}}, &resp); err != nil {
			return nil, err
		}
		file = pickMedia(resp.Data)
	}
	media, err := url.Parse(file)
	if err != nil || media.Host == "" {
		return nil, ErrNotFound
	}
	if !c.trusted(media) {
		return nil, fmt.Errorf("GIPHY прислал подозрительный адрес гифки: %s", media.Host)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, media.String(), nil)
	if err != nil {
		return nil, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("скачивание гифки: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("скачивание гифки: GIPHY ответил %d", res.StatusCode)
	}
	return res.Body, nil
}

// pickMedia выбирает, какой вариант гифки скачать: оригинальное видео
// MP4, если оно не слишком большое, иначе уменьшенное (шириной 200px),
// а в крайнем случае — сам файл .gif.
func pickMedia(g apiGIF) string {
	orig, small := g.Images.Original, g.Images.FixedWidth
	if size, _ := strconv.Atoi(orig.MP4Size); orig.MP4 != "" && size > 0 && size <= maxMP4Size {
		return orig.MP4
	}
	if small.MP4 != "" {
		return small.MP4
	}
	if orig.URL != "" {
		return orig.URL
	}
	return small.URL
}

// trusted сообщает, можно ли скачивать по адресу u: только с GIPHY
// (giphy.com и его поддомены вроде media2.giphy.com) по HTTPS или с того
// же сервера, что и API (так работает поддельный GIPHY в тестах).
func (c *Client) trusted(u *url.URL) bool {
	host := strings.ToLower(u.Hostname())
	giphyHost := host == "giphy.com" || strings.HasSuffix(host, ".giphy.com")
	return (u.Scheme == "https" && giphyHost) || (u.Scheme == c.base.Scheme && u.Host == c.base.Host)
}

// ---------- Лимит и кэш ----------

// take забирает один запрос из общего лимита. Если запросы на этот час
// закончились — BusyError с временем ожидания.
func (c *Client) take() error {
	if ok, retry := c.limit.Allow("giphy", 1); !ok {
		return &BusyError{Retry: retry}
	}
	return nil
}

// cachedSearch возвращает запомненный ответ на запрос, если он ещё свежий.
func (c *Client) cachedSearch(query string) ([]GIF, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return lookup(c.searches, query, c.now())
}

// cachedMedia возвращает запомненный адрес файла гифки id.
func (c *Client) cachedMedia(id string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return lookup(c.media, id, c.now())
}

// remember запоминает ответ на поисковый запрос и адреса файлов из него.
func (c *Client) remember(query string, gifs []GIF, files map[string]string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	expires := now.Add(cacheTTL)
	c.searches = prune(c.searches, maxSearches-1, now)
	c.searches[query] = entry[[]GIF]{gifs, expires}
	c.media = prune(c.media, maxMedia-len(files), now)
	for id, file := range files {
		c.media[id] = entry[string]{file, expires}
	}
}

// lookup достаёт из кэша m свежее значение по ключу key.
func lookup[T any](m map[string]entry[T], key string, now time.Time) (T, bool) {
	e, ok := m[key]
	if !ok || now.After(e.expires) {
		var zero T // «пустое» значение типа T: nil для списка, "" для строки
		return zero, false
	}
	return e.value, true
}

// prune следит, чтобы в кэше m было не больше room записей: если их
// больше, сначала выбрасывает устаревшие, а если и этого мало — очищает
// кэш целиком. Так кэш не растёт бесконечно, даже если бот ищет миллион
// разных слов.
func prune[T any](m map[string]entry[T], room int, now time.Time) map[string]entry[T] {
	if len(m) <= room {
		return m
	}
	for k, e := range m {
		if now.After(e.expires) {
			delete(m, k)
		}
	}
	if len(m) > room {
		return make(map[string]entry[T])
	}
	return m
}

// get делает GET-запрос к API и разбирает JSON-ответ в out.
func (c *Client) get(ctx context.Context, path string, params url.Values, out any) error {
	u := *c.base
	u.Path += "/" + path
	u.RawQuery = params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		// В тексте такой ошибки есть полный адрес запроса — вместе с ключом.
		// Чтобы ключ не попал в лог, оставляем только саму причину.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return fmt.Errorf("GIPHY недоступен: %w", err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("GIPHY ответил %d (проверьте ключ GIPHY_API_KEY)", res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, maxJSONSize)).Decode(out)
}
