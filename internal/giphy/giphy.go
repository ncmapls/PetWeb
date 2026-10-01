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
	"time"
)

// DefaultBaseURL — адрес GIPHY API.
const DefaultBaseURL = "https://api.giphy.com/v1"

const (
	searchLimit = 24      // сколько гифок показывать за раз
	rating      = "pg-13" // возрастной рейтинг: без откровенного контента
	maxMP4Size  = 8 << 20 // оригинальное видео больше 8 МБ не берём — берём уменьшенное
	maxJSONSize = 4 << 20 // предел для ответа API, чтобы не читать бесконечно
)

var (
	// ErrDisabled — нет ключа API, поиск выключен.
	ErrDisabled = errors.New("поиск GIF не настроен: нет ключа GIPHY_API_KEY")
	// ErrNotFound — такой гифки на GIPHY нет.
	ErrNotFound = errors.New("GIF не найден")
)

// idRe — так выглядят id гифок GIPHY: только латиница и цифры.
// Проверка не даёт подставить в адрес запроса что-то постороннее.
var idRe = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)

// Client — клиент GIPHY API.
type Client struct {
	key  string
	base *url.URL // адрес API; в тестах — поддельный сервер
	http *http.Client
}

// New создаёт клиент. key — ключ API ("" — поиск выключен),
// baseURL — адрес API ("" — настоящий GIPHY).
func New(key, baseURL string) (*Client, error) {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	base, err := url.Parse(strings.TrimSuffix(baseURL, "/"))
	if err != nil || base.Host == "" {
		return nil, fmt.Errorf("некорректный адрес GIPHY API %q", baseURL)
	}
	return &Client{key: key, base: base, http: &http.Client{Timeout: 15 * time.Second}}, nil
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
func (c *Client) Search(ctx context.Context, query string) ([]GIF, error) {
	if !c.Enabled() {
		return nil, ErrDisabled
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
	}
	return gifs, nil
}

// Open скачивает гифку с GIPHY, чтобы сохранить её у нас. Возвращает
// тело ответа — его нужно закрыть.
//
// Как это работает: по id спрашиваем у API адреса вариантов гифки,
// выбираем подходящий (pickMedia) и скачиваем его — но только если
// адрес ведёт на сам GIPHY (trusted). Иначе ответ API мог бы заставить
// наш сервер скачать что угодно откуда угодно.
func (c *Client) Open(ctx context.Context, id string) (io.ReadCloser, error) {
	if !c.Enabled() {
		return nil, ErrDisabled
	}
	if !idRe.MatchString(id) {
		return nil, ErrNotFound
	}
	var resp struct {
		Data apiGIF `json:"data"`
	}
	if err := c.get(ctx, "gifs/"+id, url.Values{"api_key": {c.key}}, &resp); err != nil {
		return nil, err
	}
	media, err := url.Parse(pickMedia(resp.Data))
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
