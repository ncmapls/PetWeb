package model

// sticker.go — стикеры: встроенные наборы и ссылки на стикеры.
//
// В сообщении стикер хранится короткой ссылкой:
//   - "cat/hello" — встроенный стикер: набор cat, картинка hello
//     (файл web/static/stickers/cat/hello.svg);
//   - "u/<имя файла>" — свой стикер, который человек загрузил сам.
//     Картинка лежит в хранилище media, как аватары.

import (
	"slices"
	"strings"
)

// StickerPack — встроенный набор стикеров.
type StickerPack struct {
	ID       string   // папка с картинками в web/static/stickers
	Title    string   // название набора в панели
	Stickers []string // имена картинок без .svg, в порядке показа
}

// BuiltinPacks — встроенные наборы стикеров. Картинки нарисованы
// в SVG — это векторный формат, поэтому они чёткие при любом размере.
var BuiltinPacks = []StickerPack{
	{
		ID:    "cat",
		Title: "Котик Пет",
		Stickers: []string{
			"hello", "love", "lol", "cry", "angry", "wow",
			"ok", "thanks", "sleep", "think", "party", "coffee",
		},
	},
}

// Sticker — свой стикер в наборе пользователя.
type Sticker struct {
	ID     int64
	UserID int64
	File   string // имя картинки в хранилище media
}

// userStickerPrefix — начало ссылки на свой стикер: "u/<файл>".
const userStickerPrefix = "u/"

// Ref — ссылка на стикер, которая сохраняется в сообщении.
func (s Sticker) Ref() string { return userStickerPrefix + s.File }

// IsBuiltinSticker сообщает, что ref — стикер из встроенного набора
// ("набор/имя"). Всё, чего нет в BuiltinPacks, отклоняется: так в
// сообщение не попадёт ссылка на несуществующую картинку.
func IsBuiltinSticker(ref string) bool {
	pack, name, ok := strings.Cut(ref, "/")
	if !ok {
		return false
	}
	for _, p := range BuiltinPacks {
		if p.ID == pack {
			return slices.Contains(p.Stickers, name)
		}
	}
	return false
}

// UserStickerFile достаёт имя файла из ссылки на свой стикер "u/<файл>".
// ok=false — это не свой стикер (или имя файла подозрительное: с папками).
func UserStickerFile(ref string) (file string, ok bool) {
	file, ok = strings.CutPrefix(ref, userStickerPrefix)
	return file, ok && file != "" && !strings.ContainsAny(file, `/\`)
}
