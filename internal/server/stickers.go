package server

// stickers.go — стикеры и GIF:
//   - данные для панели «Эмодзи / Стикеры / GIF» в поле ввода;
//   - свои стикеры: загрузка картинки, удаление, сохранение чужого стикера;
//   - поиск GIF через GIPHY (ключ остаётся на сервере);
//   - сборка сообщений-стикеров и сообщений-GIF для отправки.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ncmapls/PetWeb/internal/giphy"
	"github.com/ncmapls/PetWeb/internal/media"
	"github.com/ncmapls/PetWeb/internal/model"
	"github.com/ncmapls/PetWeb/internal/storage"
	"github.com/ncmapls/PetWeb/internal/view"
)

const (
	// maxRecentGifs — сколько недавних гифок показывать в панели.
	maxRecentGifs = 24
	// giphyFilePrefix — так называется скачанная гифка: "giphy-<id>".
	// По этому имени её находят, чтобы не качать повторно.
	giphyFilePrefix = "giphy-"
	// maxGifQuery — предел длины поискового запроса.
	maxGifQuery = 100
)

// errGiphy — не удалось скачать гифку с GIPHY (сеть, ключ и т.п.).
// Это не вина человека, поэтому ответ — 502, а не «ошибка в форме».
var errGiphy = errors.New("GIPHY")

// ---------- Данные для панели ----------

// stickerJSON — стикер в панели.
type stickerJSON struct {
	ID  int64  `json:"id,omitempty"` // id своего стикера — чтобы его можно было удалить
	Ref string `json:"ref"`          // что отправить в сообщении
	URL string `json:"url"`          // адрес картинки
}

// packJSON — встроенный набор стикеров.
type packJSON struct {
	ID       string        `json:"id"`
	Title    string        `json:"title"`
	Stickers []stickerJSON `json:"stickers"`
}

// recentGifJSON — недавно отправленная гифка.
type recentGifJSON struct {
	Msg   int64  `json:"msg"`   // сообщение, из которого её можно отправить снова
	URL   string `json:"url"`   // адрес файла
	Video bool   `json:"video"` // это видео MP4, а не картинка .gif
}

// pickerAPI отдаёт всё для панели в поле ввода (GET /api/picker):
// встроенные наборы стикеров, свои стикеры, недавние гифки и включён ли
// поиск GIF. Эмодзи в ответе нет — их список лежит в самом JS.
func (s *Server) pickerAPI(w http.ResponseWriter, r *http.Request, me *model.User) {
	resp := struct {
		Packs      []packJSON      `json:"packs"`
		Mine       []stickerJSON   `json:"mine"`
		RecentGifs []recentGifJSON `json:"recentGifs"`
		Giphy      bool            `json:"giphy"`
	}{Mine: []stickerJSON{}, RecentGifs: []recentGifJSON{}, Giphy: s.gifs.Enabled()}

	for _, p := range model.BuiltinPacks {
		pack := packJSON{ID: p.ID, Title: p.Title}
		for _, name := range p.Stickers {
			ref := p.ID + "/" + name
			pack.Stickers = append(pack.Stickers, stickerJSON{Ref: ref, URL: view.StickerURL(ref)})
		}
		resp.Packs = append(resp.Packs, pack)
	}

	mine, err := s.store.Stickers(me.ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	for _, st := range mine {
		resp.Mine = append(resp.Mine, stickerJSON{ID: st.ID, Ref: st.Ref(), URL: media.URL(st.File)})
	}

	gifs, err := s.store.RecentGifs(me.ID, maxRecentGifs)
	if err != nil {
		s.serverError(w, err)
		return
	}
	for _, m := range gifs {
		resp.RecentGifs = append(resp.RecentGifs, recentGifJSON{
			Msg:   m.ID,
			URL:   fmt.Sprintf("/files/%d", m.ID),
			Video: m.FileType == "video/mp4",
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

// ---------- Свои стикеры ----------

// stickerUpload добавляет в набор свой стикер из картинки (POST /stickers).
// Картинка проверяется и сохраняется так же, как аватар (пакет media):
// JPEG, PNG, GIF или WebP до 5 МБ. Лучше всего — PNG или WebP с прозрачным фоном.
func (s *Server) stickerUpload(w http.ResponseWriter, r *http.Request, me *model.User) {
	const maxBody = media.MaxImageSize + 1<<20
	if ok, retry := s.allowUpload(r, me, maxBody); !ok {
		setRetryAfter(w, retry)
		writeJSON(w, http.StatusTooManyRequests, errorJSON{limitMessage("Вы загрузили слишком много файлов за час", retry)})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSON(w, http.StatusRequestEntityTooLarge, errorJSON{"Стикер: " + media.ErrTooLarge.Error()})
		} else {
			writeJSON(w, http.StatusBadRequest, errorJSON{"Не удалось загрузить стикер"})
		}
		return
	}
	files := r.MultipartForm.File["sticker"]
	if len(files) == 0 {
		writeJSON(w, http.StatusBadRequest, errorJSON{"Выберите картинку для стикера"})
		return
	}
	name, err := s.images.Save(files[0])
	if isUserFileError(err) {
		writeJSON(w, http.StatusUnprocessableEntity, errorJSON{"Стикер: " + err.Error()})
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	st, err := s.store.AddSticker(me.ID, name)
	if err != nil {
		s.images.Remove(name)
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stickerJSON{ID: st.ID, Ref: st.Ref(), URL: media.URL(name)})
}

// stickerDelete убирает стикер из своего набора (POST /stickers/{id}/delete).
// Картинка остаётся: этот стикер могли уже отправить в чат.
func (s *Server) stickerDelete(w http.ResponseWriter, r *http.Request, me *model.User) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	deleted, err := s.store.DeleteSticker(me.ID, id)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if !deleted {
		http.NotFound(w, r) // не свой стикер — как будто его нет
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// stickerSave сохраняет к себе чужой стикер, присланный в чате
// (POST /stickers/save, поле ref="u/<файл>"). Сохранить можно только
// картинку, которая действительно чей-то стикер, а не любую из хранилища.
func (s *Server) stickerSave(w http.ResponseWriter, r *http.Request, me *model.User) {
	file, ok := model.UserStickerFile(r.FormValue("ref"))
	if !ok {
		writeJSON(w, http.StatusUnprocessableEntity, errorJSON{"Такой стикер сохранить нельзя"})
		return
	}
	known, err := s.store.IsStickerFile(file)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if !known {
		writeJSON(w, http.StatusNotFound, errorJSON{"Стикер не найден"})
		return
	}
	st, err := s.store.AddSticker(me.ID, file)
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stickerJSON{ID: st.ID, Ref: st.Ref(), URL: media.URL(file)})
}

// ---------- Поиск GIF ----------

// gifsAPI ищет гифки на GIPHY (GET /api/gifs?q=...). Пустой запрос —
// популярные сейчас. Если ключа нет, отвечает enabled=false: панель
// покажет подсказку, как включить поиск.
//
// Ограничений два: у каждого человека — своё (не больше 20 поисков
// подряд), и общее на весь сайт — столько запросов в час, сколько
// разрешает ключ GIPHY (его считает пакет giphy).
func (s *Server) gifsAPI(w http.ResponseWriter, r *http.Request, me *model.User) {
	type response struct {
		Enabled bool        `json:"enabled"`
		GIFs    []giphy.GIF `json:"gifs"`
	}
	if !s.gifs.Enabled() {
		writeJSON(w, http.StatusOK, response{GIFs: []giphy.GIF{}})
		return
	}
	// tooOften — ответ «слишком часто, подождите».
	tooOften := func(retry time.Duration, what string) {
		setRetryAfter(w, retry)
		writeJSON(w, http.StatusTooManyRequests, errorJSON{limitMessage(what, retry)})
	}
	if ok, retry := s.limits.gifs.Allow(userKey(me), 1); !ok {
		tooOften(retry, "Слишком много поисков GIF подряд")
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(q) > maxGifQuery {
		q = string([]rune(q)[:maxGifQuery])
	}
	gifs, err := s.gifs.Search(r.Context(), q)
	var busy *giphy.BusyError
	switch {
	case errors.As(err, &busy):
		tooOften(busy.Retry, "Запросы к GIPHY на этот час закончились")
		return
	case err != nil:
		log.Printf("поиск GIF: %v", err)
		writeJSON(w, http.StatusBadGateway, errorJSON{"GIPHY сейчас не отвечает, попробуйте позже"})
		return
	}
	writeJSON(w, http.StatusOK, response{Enabled: true, GIFs: gifs})
}

// ---------- Сообщения-стикеры и сообщения-GIF ----------

// stickerMessage собирает сообщение-стикер. Встроенный стикер может
// отправить любой, свой — только из своего набора.
func (s *Server) stickerMessage(me *model.User, ref string) (*model.Message, error) {
	if !model.IsBuiltinSticker(ref) {
		file, ok := model.UserStickerFile(ref)
		if !ok {
			return nil, model.ValidationError("Такого стикера нет")
		}
		has, err := s.store.HasSticker(me.ID, file)
		if err != nil {
			return nil, err
		}
		if !has {
			return nil, model.ValidationError("Этого стикера нет в вашем наборе")
		}
	}
	return &model.Message{SenderID: me.ID, Kind: model.KindSticker, Sticker: ref}, nil
}

// gifMessage собирает сообщение-GIF одним из двух способов:
//   - gif_from — ещё раз отправить уже отправленную гифку (из «Недавних»):
//     новое сообщение ссылается на тот же файл, ничего не копируется;
//   - giphy — гифка из поиска: скачиваем её к себе (giphyFile), чтобы
//     у собеседника она не грузилась с чужого сайта.
//
// Новый скачанный файл записывается в fresh — его удалят, если
// сообщение не сохранится.
func (s *Server) gifMessage(ctx context.Context, me *model.User, form *messageForm, fresh map[string]bool) (*model.Message, error) {
	var src *model.Message
	switch {
	case form.gifFrom > 0:
		m, err := s.store.MessageByID(form.gifFrom)
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			return nil, err
		}
		// Повторить можно только гифку из своего чата — чужие не видны.
		member := false
		if err == nil && m.Kind == model.KindGIF {
			if member, err = s.store.IsMember(m.ChatID, me.ID); err != nil {
				return nil, err
			}
		}
		if !member {
			return nil, model.ValidationError("Такой GIF не найден")
		}
		src = m
	case form.giphy != "":
		m, isNew, err := s.giphyFile(ctx, form.giphy)
		if err != nil {
			return nil, err
		}
		if isNew {
			fresh[m.File] = true
		}
		src = m
	default:
		return nil, model.ValidationError("Не выбран GIF")
	}
	return &model.Message{
		SenderID: me.ID,
		Kind:     model.KindGIF,
		File:     src.File,
		FileName: src.FileName,
		FileType: src.FileType,
		FileSize: src.FileSize,
	}, nil
}

// giphyFile возвращает файл гифки с GIPHY. Если эту гифку уже кто-то
// отправлял, берём скачанный тогда файл (isNew=false), иначе скачиваем.
// Скачанное проверяется так же, как любой файл: тип — по содержимому.
func (s *Server) giphyFile(ctx context.Context, id string) (m *model.Message, isNew bool, err error) {
	name := giphyFilePrefix + id
	cached, err := s.store.GifByFileName(name)
	if err == nil {
		return cached, false, nil
	}
	if !errors.Is(err, storage.ErrNotFound) {
		return nil, false, err
	}

	body, err := s.gifs.Open(ctx, id)
	var busy *giphy.BusyError
	switch {
	case errors.Is(err, giphy.ErrDisabled):
		return nil, false, model.ValidationError("Поиск GIF не настроен")
	case errors.Is(err, giphy.ErrNotFound):
		return nil, false, model.ValidationError("Такой GIF не найден")
	case errors.As(err, &busy):
		return nil, false, err // лимит запросов к GIPHY — sendMessage попросит подождать
	case err != nil:
		return nil, false, fmt.Errorf("%w: %v", errGiphy, err)
	}
	defer body.Close()

	f, err := s.files.Save(body)
	if err != nil {
		return nil, false, fmt.Errorf("%w: %v", errGiphy, err)
	}
	if f.Type != "video/mp4" && f.Type != "image/gif" {
		s.files.Remove(f.Name)
		return nil, false, fmt.Errorf("%w: вместо гифки пришёл файл %s", errGiphy, f.Type)
	}
	return &model.Message{Kind: model.KindGIF, File: f.Name, FileName: name, FileType: f.Type, FileSize: f.Size}, true, nil
}
