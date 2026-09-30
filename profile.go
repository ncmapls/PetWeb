package main

// profile.go — заполнение и редактирование профиля, страница профиля
// и управление фотографиями.

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxAboutLen        = 500 // символов в поле «О себе»
	maxPhotosPerUpload = 10  // файлов за одну загрузку
)

// nicknameRe — никнейм: 3–32 символа, латиница, цифры и "_", первая — буква.
// Правило похоже на username в Telegram.
var nicknameRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{2,31}$`)

// home — главная страница: слева поиск, справа заглушка
// «выберите собеседника» (как пустой экран в Telegram).
func (a *App) home(w http.ResponseWriter, r *http.Request, me *User) {
	a.render(w, r, http.StatusOK, "home.html", &PageData{Me: me})
}

// ---------- Заполнение и редактирование профиля ----------

// formFromUser заполняет форму текущими данными профиля.
func formFromUser(u *User) FormValues {
	return FormValues{Nickname: u.Nickname, About: u.About, BirthDate: u.BirthDate}
}

// setupPage — шаг 2 регистрации: заполнение профиля.
// Тем, у кого профиль уже есть, этот шаг не нужен — ведём в настройки.
func (a *App) setupPage(w http.ResponseWriter, r *http.Request, me *User) {
	if me.HasProfile() {
		http.Redirect(w, r, "/settings", http.StatusSeeOther)
		return
	}
	a.render(w, r, http.StatusOK, "setup.html", &PageData{Me: me, Form: formFromUser(me)})
}

func (a *App) setupSubmit(w http.ResponseWriter, r *http.Request, me *User) {
	a.saveProfile(w, r, me, "setup.html")
}

// settingsPage — редактирование уже заполненного профиля.
func (a *App) settingsPage(w http.ResponseWriter, r *http.Request, me *User) {
	a.render(w, r, http.StatusOK, "settings.html", &PageData{Me: me, Form: formFromUser(me)})
}

func (a *App) settingsSubmit(w http.ResponseWriter, r *http.Request, me *User) {
	a.saveProfile(w, r, me, "settings.html")
}

// validateProfile проверяет поля формы и возвращает текст ошибки
// (пустая строка — всё в порядке).
func validateProfile(f FormValues) string {
	if !nicknameRe.MatchString(f.Nickname) {
		return "Никнейм: от 3 до 32 символов — латиница, цифры и «_», начинается с буквы"
	}
	if utf8.RuneCountInString(f.About) > maxAboutLen {
		return fmt.Sprintf("Поле «О себе» — не длиннее %d символов", maxAboutLen)
	}
	if f.BirthDate != "" {
		d, err := time.Parse(time.DateOnly, f.BirthDate)
		if err != nil {
			return "Некорректная дата рождения"
		}
		if d.Year() < 1900 || d.After(time.Now()) {
			return "Дата рождения должна быть между 1900 годом и сегодняшним днём"
		}
	}
	return ""
}

// saveProfile — общий обработчик форм /setup и /settings.
//
// Порядок действий:
//  1. Ограничиваем размер запроса (MaxBytesReader), чтобы нельзя было
//     отправить гигантский файл и забить диск или память.
//  2. Проверяем текстовые поля.
//  3. Если выбран новый аватар — сохраняем файл.
//  4. Обновляем запись в базе. Если никнейм занят — удаляем только что
//     сохранённый файл и показываем ошибку.
//  5. Только после успешного сохранения удаляем старый файл аватара.
func (a *App) saveProfile(w http.ResponseWriter, r *http.Request, me *User, page string) {
	data := &PageData{Me: me, Form: formFromUser(me)}

	r.Body = http.MaxBytesReader(w, r.Body, maxImageSize+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		data.Error = "Не удалось отправить форму"
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			data.Error = "Аватар: " + errTooLarge.Error()
		}
		a.render(w, r, http.StatusBadRequest, page, data)
		return
	}

	data.Form = FormValues{
		Nickname:  strings.TrimPrefix(strings.TrimSpace(r.FormValue("nickname")), "@"),
		About:     strings.TrimSpace(strings.ReplaceAll(r.FormValue("about"), "\r\n", "\n")),
		BirthDate: strings.TrimSpace(r.FormValue("birth_date")),
	}
	if msg := validateProfile(data.Form); msg != "" {
		data.Error = msg
		a.render(w, r, http.StatusUnprocessableEntity, page, data)
		return
	}

	updated := *me // копия: me остаётся исходным, если что-то пойдёт не так
	updated.Nickname = data.Form.Nickname
	updated.About = data.Form.About
	updated.BirthDate = data.Form.BirthDate

	newAvatar := ""
	if files := r.MultipartForm.File["avatar"]; len(files) > 0 && files[0].Size > 0 {
		name, err := saveImage(files[0])
		if err != nil {
			data.Error = "Аватар: " + err.Error()
			a.render(w, r, http.StatusUnprocessableEntity, page, data)
			return
		}
		newAvatar = name
		updated.Avatar = name
	} else if r.FormValue("remove_avatar") == "1" {
		updated.Avatar = ""
	}

	if err := a.updateProfile(&updated); err != nil {
		removeUpload(newAvatar)
		if errors.Is(err, errDuplicate) {
			data.Error = "Никнейм @" + updated.Nickname + " уже занят"
			a.render(w, r, http.StatusUnprocessableEntity, page, data)
			return
		}
		a.serverError(w, err)
		return
	}
	if updated.Avatar != me.Avatar {
		removeUpload(me.Avatar)
	}
	http.Redirect(w, r, "/u/"+updated.Nickname, http.StatusSeeOther)
}

// ---------- Страница профиля ----------

// profilePage показывает профиль по адресу /u/{nickname}:
// аватар, никнейм, «о себе», день рождения и галерею фотографий.
// На своём профиле дополнительно доступны загрузка и удаление фото.
func (a *App) profilePage(w http.ResponseWriter, r *http.Request, me *User) {
	user, err := a.userByNickname(r.PathValue("nickname"))
	if errors.Is(err, sql.ErrNoRows) {
		a.render(w, r, http.StatusNotFound, "not_found.html", &PageData{Me: me})
		return
	}
	if err != nil {
		a.serverError(w, err)
		return
	}
	photos, err := a.photosByUser(user.ID)
	if err != nil {
		a.serverError(w, err)
		return
	}
	a.render(w, r, http.StatusOK, "profile.html", &PageData{
		Me:      me,
		Profile: user,
		Photos:  photos,
		IsOwn:   user.ID == me.ID,
	})
}

// ---------- Фотографии ----------

// photosUpload принимает один или несколько файлов из поля "photos"
// и добавляет их в галерею. Плохие файлы пропускаются, а о проблеме
// сообщается через flash-сообщение на странице профиля
// (после POST делаем редирект, поэтому ошибку передаём через cookie).
func (a *App) photosUpload(w http.ResponseWriter, r *http.Request, me *User) {
	back := "/u/" + me.Nickname

	r.Body = http.MaxBytesReader(w, r.Body, maxPhotosPerUpload*maxImageSize+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		setFlash(w, fmt.Sprintf("Слишком большой объём: за раз — до %d файлов по 5 МБ", maxPhotosPerUpload))
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	files := r.MultipartForm.File["photos"]
	if len(files) > maxPhotosPerUpload {
		setFlash(w, fmt.Sprintf("За один раз можно загрузить не больше %d фотографий", maxPhotosPerUpload))
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}

	failed := 0
	var lastErr error
	for _, fh := range files {
		name, err := saveImage(fh)
		if err != nil {
			failed++
			lastErr = err
			continue
		}
		if err := a.addPhoto(me.ID, name); err != nil {
			removeUpload(name)
			a.serverError(w, err)
			return
		}
	}
	if failed > 0 {
		setFlash(w, fmt.Sprintf("Не загружено файлов: %d. Причина: %v", failed, lastErr))
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// photoDelete удаляет фотографию. Удалять можно только свои фото:
// для чужих отвечаем 404, чтобы не раскрывать, что такое фото существует.
func (a *App) photoDelete(w http.ResponseWriter, r *http.Request, me *User) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	photo, err := a.photoByID(id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && photo.UserID != me.ID) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		a.serverError(w, err)
		return
	}
	if err := a.deletePhoto(photo.ID); err != nil {
		a.serverError(w, err)
		return
	}
	removeUpload(photo.Filename)
	http.Redirect(w, r, "/u/"+me.Nickname, http.StatusSeeOther)
}
