package server

// search.go — поиск людей по никнейму для левой панели.
// Клик по найденному человеку открывает чат с ним.

import (
	"net/http"
	"strings"

	"github.com/ncmapls/PetWeb/internal/media"
	"github.com/ncmapls/PetWeb/internal/model"
)

// searchLimit — сколько результатов показывать в списке.
const searchLimit = 20

// searchResult — один найденный пользователь в JSON-ответе.
// Отдаём только публичные поля: логин и прочие данные не раскрываются.
type searchResult struct {
	Nickname string `json:"nickname"`
	Avatar   string `json:"avatar"` // адрес картинки или "", если аватара нет
	About    string `json:"about"`  // первая строка «о себе», для подписи в списке
	Color    int    `json:"color"`  // номер цвета кружка-заглушки (как в Telegram)
}

// searchAPI обрабатывает GET /api/search?q=... и возвращает JSON-массив.
// Его вызывает search.js по мере набора текста в поле поиска.
// Ведущий "@" в запросе игнорируется, чтобы работали и "alex", и "@alex".
func (s *Server) searchAPI(w http.ResponseWriter, r *http.Request, me *model.User) {
	q := strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("q")), "@")

	results := []searchResult{} // пустой срез, а не nil — в JSON будет [], а не null
	if q != "" {
		users, err := s.store.SearchUsers(q, me.ID, searchLimit)
		if err != nil {
			s.serverError(w, err)
			return
		}
		for _, u := range users {
			results = append(results, searchResult{
				Nickname: u.Nickname,
				Avatar:   media.URL(u.Avatar),
				About:    model.FirstLine(u.About, 80),
				Color:    u.AvatarColor(),
			})
		}
	}

	writeJSON(w, http.StatusOK, results)
}
