package server

// profile.go — главная, заполнение и редактирование профиля, страница профиля.

import (
	"errors"
	"net/http"
	"time"

	"github.com/ncmapls/PetWeb/internal/media"
	"github.com/ncmapls/PetWeb/internal/model"
	"github.com/ncmapls/PetWeb/internal/storage"
	"github.com/ncmapls/PetWeb/internal/view"
)

// home — главная: слева поиск, справа заглушка «найдите собеседника»
// (как пустой экран в Telegram, когда не открыт ни один чат).
func (s *Server) home(w http.ResponseWriter, r *http.Request, me *model.User) {
	s.render(w, r, http.StatusOK, view.PageHome, &view.Page{Me: me})
}

// formFromUser заполняет форму текущими данными профиля.
func formFromUser(u *model.User) view.Form {
	return view.Form{ProfileInput: model.ProfileInput{Nickname: u.Nickname, Tag: u.Tag, About: u.About, BirthDate: u.BirthDate}}
}

// ---------- Заполнение и редактирование ----------

// setupPage — шаг 2 регистрации: заполнение профиля.
// Тем, у кого профиль уже есть, этот шаг не нужен — ведём в настройки.
func (s *Server) setupPage(w http.ResponseWriter, r *http.Request, me *model.User) {
	if me.HasProfile() {
		http.Redirect(w, r, "/settings", http.StatusSeeOther)
		return
	}
	s.render(w, r, http.StatusOK, view.PageSetup, &view.Page{Me: me, Form: formFromUser(me)})
}

func (s *Server) setupSubmit(w http.ResponseWriter, r *http.Request, me *model.User) {
	s.saveProfile(w, r, me, view.PageSetup)
}

// settingsPage — редактирование уже заполненного профиля.
func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request, me *model.User) {
	s.render(w, r, http.StatusOK, view.PageSettings, &view.Page{Me: me, Form: formFromUser(me)})
}

func (s *Server) settingsSubmit(w http.ResponseWriter, r *http.Request, me *model.User) {
	s.saveProfile(w, r, me, view.PageSettings)
}

// saveProfile — общий обработчик форм /setup и /settings.
//
// Порядок действий:
//  1. Ограничиваем размер запроса (MaxBytesReader), чтобы нельзя было
//     отправить гигантский файл и забить диск или память.
//  2. Приводим поля к единому виду и проверяем их (пакет model).
//  3. Если выбран новый аватар — сохраняем файл.
//  4. Обновляем запись в базе. Если тег занят — удаляем только что
//     сохранённый файл и показываем ошибку.
//  5. Только после успешного сохранения удаляем старый файл аватара.
func (s *Server) saveProfile(w http.ResponseWriter, r *http.Request, me *model.User, page string) {
	data := &view.Page{Me: me, Form: formFromUser(me)}
	fail := func(status int, msg string) {
		data.Error = msg
		s.render(w, r, status, page, data)
	}

	r.Body = http.MaxBytesReader(w, r.Body, media.MaxImageSize+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail(http.StatusRequestEntityTooLarge, "Аватар: "+media.ErrTooLarge.Error())
		} else {
			fail(http.StatusBadRequest, "Не удалось отправить форму")
		}
		return
	}

	input := model.ProfileInput{
		Nickname:  r.FormValue("nickname"),
		Tag:       r.FormValue("tag"),
		About:     r.FormValue("about"),
		BirthDate: r.FormValue("birth_date"),
	}.Normalize()
	data.Form = view.Form{ProfileInput: input}
	if err := input.Validate(time.Now()); err != nil {
		fail(http.StatusUnprocessableEntity, err.Error())
		return
	}

	updated := *me // копия: me остаётся исходным, если что-то пойдёт не так
	updated.Nickname = input.Nickname
	updated.Tag = input.Tag
	updated.About = input.About
	updated.BirthDate = input.BirthDate

	newAvatar := ""
	if files := r.MultipartForm.File["avatar"]; len(files) > 0 && files[0].Size > 0 {
		name, err := s.images.Save(files[0])
		if isUserFileError(err) {
			fail(http.StatusUnprocessableEntity, "Аватар: "+err.Error())
			return
		}
		if err != nil {
			s.serverError(w, err)
			return
		}
		newAvatar = name
		updated.Avatar = name
	} else if r.FormValue("remove_avatar") == "1" {
		updated.Avatar = ""
	}

	if err := s.store.UpdateProfile(&updated); err != nil {
		s.images.Remove(newAvatar) // откатываем только что сохранённый файл
		if errors.Is(err, storage.ErrDuplicate) {
			fail(http.StatusUnprocessableEntity, "Тег @"+updated.Tag+" уже занят")
			return
		}
		s.serverError(w, err)
		return
	}
	if updated.Avatar != me.Avatar {
		s.images.Remove(me.Avatar) // старый аватар больше не нужен
	}
	http.Redirect(w, r, "/u/"+updated.Tag, http.StatusSeeOther)
}

// ---------- Страница профиля ----------

// profilePage показывает профиль по адресу /u/{tag}:
// аватар, никнейм и тег, «о себе», день рождения и галерею фотографий.
// На своём профиле дополнительно доступны загрузка и удаление фото.
func (s *Server) profilePage(w http.ResponseWriter, r *http.Request, me *model.User) {
	user, err := s.store.UserByTag(r.PathValue("tag"))
	if errors.Is(err, storage.ErrNotFound) {
		s.render(w, r, http.StatusNotFound, view.PageNotFound, &view.Page{Me: me})
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	photos, err := s.store.PhotosByUser(user.ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	s.render(w, r, http.StatusOK, view.PageProfile, &view.Page{
		Me:      me,
		Profile: user,
		Photos:  photos,
		IsOwn:   user.ID == me.ID,
	})
}
